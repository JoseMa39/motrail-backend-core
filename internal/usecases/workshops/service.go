package workshops

import (
	"context"
	"errors"
	policy "github.com/JoseMa39/motrail-backend-core/internal/domain/access"
	identity "github.com/JoseMa39/motrail-backend-core/internal/domain/identity"
	organizations "github.com/JoseMa39/motrail-backend-core/internal/domain/organizations"
	domain "github.com/JoseMa39/motrail-backend-core/internal/domain/workshops"
	"github.com/JoseMa39/motrail-backend-core/internal/usecases/access"
	"time"
)

type Service struct{ access.Scope }

func (s Service) SaveWorkshop(ctx context.Context, p identity.Principal, request, orgID, id string, profile organizations.Profile, create bool) error {
	if id == "" || !access.ValidProfile(profile) {
		return identity.ErrInvalid
	}
	action := "workshop.updated"
	if create {
		action = "workshop.created"
	}
	return s.Mutate(ctx, p, policy.Event{ID: request, OrganizationID: orgID, WorkshopID: id, TargetID: id, Action: action}, func(tx access.Transaction, actor identity.User, org organizations.Organization, role identity.Role, now time.Time) error {
		workshop, err := tx.Workshop(org.ID, id)
		if create {
			if !access.Administrator(role) {
				return identity.ErrDenied
			}
			if err == nil {
				return identity.ErrConflict
			}
			if !errors.Is(err, identity.ErrNotFound) {
				return err
			}
			workshop = domain.Workshop{ID: id, OrganizationID: org.ID, CreatedAt: now}
		} else {
			if err != nil {
				return err
			}
			effective := policy.WorkshopRole(actor, org, workshop, false)
			if effective == "" {
				return identity.ErrNotFound
			}
			if !access.Administrator(effective) && effective != identity.Manager {
				return identity.ErrDenied
			}
		}
		workshop.Profile, workshop.UpdatedAt = profile, now
		return tx.SaveWorkshop(workshop)
	})
}

func (s Service) ArchiveWorkshop(ctx context.Context, p identity.Principal, request, orgID, id string, archived bool) error {
	action := "workshop.restored"
	if archived {
		action = "workshop.archived"
	}
	return s.Mutate(ctx, p, policy.Event{ID: request, OrganizationID: orgID, WorkshopID: id, TargetID: id, Action: action}, func(tx access.Transaction, _ identity.User, org organizations.Organization, role identity.Role, now time.Time) error {
		if !access.Administrator(role) {
			return identity.ErrDenied
		}
		workshop, err := tx.Workshop(org.ID, id)
		if err != nil {
			return err
		}
		if workshop.Archived == archived {
			return identity.ErrConflict
		}
		if archived {
			count, err := tx.ActiveWorkshopCount(org.ID)
			if err != nil {
				return err
			}
			if count <= 1 {
				return identity.ErrConflict
			}
		}
		workshop.Archived, workshop.UpdatedAt = archived, now
		return tx.SaveWorkshop(workshop)
	})
}

func (s Service) ListWorkshops(ctx context.Context, p identity.Principal, orgID, after string, historical bool) (page access.Page[access.Workspace], err error) {
	err = s.Store.Read(ctx, func(r access.Reader) error {
		page = access.Page[access.Workspace]{Items: []access.Workspace{}}
		user, err := access.Actor(r, p)
		if err != nil {
			return err
		}
		org, _, err := access.Organization(r, orgID, user)
		if err != nil {
			return err
		}
		for {
			workshops, err := r.Workshops(orgID, after, access.PageSize)
			if err != nil {
				return err
			}
			for _, workshop := range workshops {
				role := policy.WorkshopRole(user, org, workshop, historical)
				if role == "" {
					continue
				}
				if len(page.Items) == access.PageSize {
					page.Next = page.Items[access.PageSize-1].WorkshopID
					return nil
				}
				page.Items = append(page.Items, access.Workspace{OrganizationID: orgID, WorkshopID: workshop.ID, Name: workshop.Profile.Name, Location: access.Location(workshop.Profile), Role: role, Archived: workshop.Archived})
			}
			if len(workshops) < access.PageSize {
				return nil
			}
			after = workshops[len(workshops)-1].ID
		}
	})
	return
}

func (s Service) WorkshopProfile(ctx context.Context, p identity.Principal, orgID, id string) (profile organizations.Profile, err error) {
	err = s.Store.Read(ctx, func(r access.Reader) error {
		user, err := access.Actor(r, p)
		if err != nil {
			return err
		}
		org, _, err := access.Organization(r, orgID, user)
		if err != nil {
			return err
		}
		workshop, err := r.Workshop(orgID, id)
		if err != nil {
			return err
		}
		role := policy.WorkshopRole(user, org, workshop, false)
		if role == "" {
			return identity.ErrNotFound
		}
		if !access.Administrator(role) && role != identity.Manager {
			return identity.ErrDenied
		}
		profile = domain.EffectiveProfile(org, workshop)
		return nil
	})
	return
}

func (s Service) CheckWorkspace(ctx context.Context, p identity.Principal, orgID, id string, historical bool) (workspace access.Workspace, err error) {
	err = s.Store.Read(ctx, func(r access.Reader) error {
		user, err := access.Actor(r, p)
		if err != nil {
			return err
		}
		org, _, err := access.Organization(r, orgID, user)
		if err != nil {
			return err
		}
		workshop, err := r.Workshop(orgID, id)
		if err != nil {
			return err
		}
		role := policy.WorkshopRole(user, org, workshop, historical)
		if role == "" {
			return identity.ErrNotFound
		}
		workspace = access.Workspace{OrganizationID: orgID, WorkshopID: id, Name: workshop.Profile.Name, Location: access.Location(workshop.Profile), Role: role, Archived: workshop.Archived}
		return nil
	})
	return
}

func (s Service) Details(ctx context.Context, principal identity.Principal, orgID, id string) (profile organizations.Profile, role identity.Role, err error) {
	err = s.Store.Read(ctx, func(r access.Reader) error {
		user, err := access.Actor(r, principal)
		if err != nil {
			return err
		}
		org, _, err := access.Organization(r, orgID, user)
		if err != nil {
			return err
		}
		workshop, err := r.Workshop(orgID, id)
		if err != nil {
			return err
		}
		role = policy.WorkshopRole(user, org, workshop, false)
		if role == "" {
			return identity.ErrNotFound
		}
		profile = workshop.Profile
		return nil
	})
	return
}

func (s Service) UpdateDetails(ctx context.Context, principal identity.Principal, request, orgID, id string, patch access.EntityProfile) error {
	return s.Mutate(ctx, principal, policy.Event{ID: request, OrganizationID: orgID, WorkshopID: id, TargetID: id, Action: "workshop.updated"}, func(tx access.Transaction, actor identity.User, org organizations.Organization, _ identity.Role, now time.Time) error {
		workshop, err := tx.Workshop(org.ID, id)
		if err != nil {
			return err
		}
		role := policy.WorkshopRole(actor, org, workshop, false)
		if role == "" {
			return identity.ErrNotFound
		}
		if !access.Administrator(role) && role != identity.Manager {
			return identity.ErrDenied
		}
		if err := patch.Apply(&workshop.Profile); err != nil {
			return err
		}
		workshop.UpdatedAt = now
		return tx.SaveWorkshop(workshop)
	})
}
