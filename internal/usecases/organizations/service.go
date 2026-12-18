package organizations

import (
	"context"
	"errors"
	policy "github.com/JoseMa39/motrail-backend-core/internal/domain/access"
	identity "github.com/JoseMa39/motrail-backend-core/internal/domain/identity"
	domain "github.com/JoseMa39/motrail-backend-core/internal/domain/organizations"
	"github.com/JoseMa39/motrail-backend-core/internal/usecases/access"
	"time"
)

type Service struct{ access.Scope }

func (s Service) CreateOrganization(ctx context.Context, principal identity.Principal, eventID, orgID string, profile domain.Profile) error {
	ownerID := principal.UserID
	email, err := identity.NormalizeEmail(principal.VerifiedEmail)
	if ownerID == "" || err != nil {
		return identity.ErrUnauthenticated
	}
	if eventID == "" || orgID == "" || !access.ValidProfile(profile) {
		return identity.ErrInvalid
	}
	now := s.Now()
	return s.Store.Write(ctx, func(tx access.Transaction) error {
		owner, err := tx.User(ownerID)
		if err != nil {
			return err
		}
		if !owner.Verified || owner.Email != email {
			return identity.ErrDenied
		}
		prior, err := tx.Event(eventID)
		if err == nil {
			if prior.Action == "organization.created" && prior.OrganizationID == orgID && prior.TargetID == ownerID {
				return nil
			}
			return identity.ErrConflict
		}
		if !errors.Is(err, identity.ErrNotFound) {
			return err
		}
		if err = tx.InsertOrganization(domain.Organization{ID: orgID, OwnerUserID: ownerID, Profile: profile, CreatedAt: now, UpdatedAt: now, Version: 1}); err != nil {
			return err
		}
		owner.Organizations = append(owner.Organizations, identity.Membership{
			OrganizationID: orgID, Role: identity.Owner, Active: true, UpdatedAt: now,
		})
		if err = tx.SaveUser(owner); err != nil {
			return err
		}
		return tx.AppendEvent(policy.Event{ID: eventID, OrganizationID: orgID, ActorID: ownerID, TargetID: ownerID, Action: "organization.created", At: now})
	})
}

func (s Service) SaveOrganization(ctx context.Context, p identity.Principal, request, orgID string, profile domain.Profile) error {
	if !access.ValidProfile(profile) {
		return identity.ErrInvalid
	}
	return s.Mutate(ctx, p, policy.Event{ID: request, OrganizationID: orgID, TargetID: orgID, Action: "organization.updated"}, func(tx access.Transaction, _ identity.User, org domain.Organization, role identity.Role, now time.Time) error {
		if !access.Administrator(role) {
			return identity.ErrDenied
		}
		org.Profile, org.UpdatedAt = profile, now
		return tx.UpdateOrganization(org)
	})
}

func (s Service) ListOrganizations(ctx context.Context, p identity.Principal, after string) (page access.Page[access.Workspace], err error) {
	err = s.Store.Read(ctx, func(r access.Reader) error {
		page = access.Page[access.Workspace]{Items: []access.Workspace{}}
		user, err := access.Actor(r, p)
		if err != nil {
			return err
		}
		orgs, err := r.Organizations(user, after, access.PageSize+1)
		if err != nil {
			return err
		}
		for _, org := range orgs {
			if len(page.Items) == access.PageSize {
				page.Next = page.Items[access.PageSize-1].OrganizationID
				break
			}
			page.Items = append(page.Items, access.Workspace{OrganizationID: org.ID, Name: org.Profile.Name, Location: access.Location(org.Profile), Role: policy.OrganizationRole(user, org)})
		}
		return nil
	})
	return
}

func (s Service) OrganizationProfile(ctx context.Context, p identity.Principal, orgID string) (profile domain.Profile, err error) {
	err = s.Store.Read(ctx, func(r access.Reader) error {
		user, err := access.Actor(r, p)
		if err != nil {
			return err
		}
		org, role, err := access.Organization(r, orgID, user)
		if err != nil {
			return err
		}
		if !access.Administrator(role) {
			return identity.ErrDenied
		}
		profile = org.Profile
		return nil
	})
	return
}

func (s Service) Details(ctx context.Context, principal identity.Principal, id string) (profile domain.Profile, role identity.Role, err error) {
	err = s.Store.Read(ctx, func(r access.Reader) error {
		user, err := access.Actor(r, principal)
		if err != nil {
			return err
		}
		org, assigned, err := access.Organization(r, id, user)
		profile, role = org.Profile, assigned
		return err
	})
	return
}

func (s Service) UpdateDetails(ctx context.Context, principal identity.Principal, request, id string, patch access.EntityProfile) error {
	return s.Mutate(ctx, principal, policy.Event{ID: request, OrganizationID: id, TargetID: id, Action: "organization.updated"}, func(tx access.Transaction, _ identity.User, org domain.Organization, role identity.Role, now time.Time) error {
		if !access.Administrator(role) {
			return identity.ErrDenied
		}
		if err := patch.Apply(&org.Profile); err != nil {
			return err
		}
		org.UpdatedAt = now
		return tx.UpdateOrganization(org)
	})
}
