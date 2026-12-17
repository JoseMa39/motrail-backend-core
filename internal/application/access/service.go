package access

import (
	"context"
	"errors"
	"strings"
	"time"

	d "github.com/JoseMa39/motrail-backend-core/internal/domain/access"
)

type Service struct {
	Store Store
	Clock func() time.Time
}

func (s Service) now() time.Time {
	if s.Clock != nil {
		return s.Clock().UTC()
	}
	return time.Now().UTC()
}

func actor(r Reader, p d.Principal) (d.User, error) {
	if p.UserID == "" {
		return d.User{}, d.ErrUnauthenticated
	}
	user, err := r.User(p.UserID)
	if errors.Is(err, d.ErrNotFound) {
		return user, d.ErrUnauthenticated
	}
	return user, err
}

func organization(r Reader, id string, user d.User) (d.Organization, d.Role, error) {
	org, err := r.Organization(id)
	if err != nil {
		return org, "", err
	}
	role := d.OrganizationRole(user, org)
	if role == "" {
		return org, "", d.ErrNotFound
	}
	return org, role, nil
}

func administrator(role d.Role) bool { return role == d.Owner || role == d.Admin }

func validProfile(profile d.Profile) bool {
	return strings.TrimSpace(profile.Name) != "" && len(profile.Name) <= 100 &&
		len(profile.Email) <= 254 && len(profile.Address) <= 250 && len(profile.Logo) <= 250 &&
		len(profile.Phone) <= 50 && len(profile.TaxID) <= 50 && len(profile.LegalName) <= 250
}

func (s Service) mutate(ctx context.Context, p d.Principal, event d.Event, apply func(Transaction, d.User, d.Organization, d.Role, time.Time) error) error {
	if event.ID == "" || event.OrganizationID == "" {
		return d.ErrInvalid
	}
	event.ActorID, event.At = p.UserID, s.now()
	return s.Store.Write(ctx, func(tx Transaction) error {
		user, err := actor(tx, p)
		if err != nil {
			return err
		}
		org, role, err := organization(tx, event.OrganizationID, user)
		if err != nil {
			return err
		}
		if err = tx.LockOrganization(org.ID); err != nil {
			return err
		}
		previous, err := tx.Event(event.ID)
		if err == nil {
			if previous.ActorID == event.ActorID && previous.OrganizationID == org.ID &&
				previous.WorkshopID == event.WorkshopID && previous.TargetID == event.TargetID && previous.Action == event.Action {
				return nil
			}
			return d.ErrConflict
		}
		if !errors.Is(err, d.ErrNotFound) {
			return err
		}
		if err = apply(tx, user, org, role, event.At); err != nil {
			return err
		}
		return tx.AppendEvent(event)
	})
}

func (s Service) Provision(ctx context.Context, eventID, orgID, ownerID string, profile d.Profile) error {
	if eventID == "" || orgID == "" || ownerID == "" || !validProfile(profile) {
		return d.ErrInvalid
	}
	now := s.now()
	return s.Store.Write(ctx, func(tx Transaction) error {
		owner, err := tx.User(ownerID)
		if err != nil {
			return err
		}
		if !owner.Verified {
			return d.ErrDenied
		}
		if err = tx.LockUser(owner); err != nil {
			return err
		}
		prior, err := tx.Event(eventID)
		if err == nil {
			if prior.Action == "organization.provisioned" && prior.OrganizationID == orgID && prior.TargetID == ownerID {
				return nil
			}
			return d.ErrConflict
		}
		if !errors.Is(err, d.ErrNotFound) {
			return err
		}
		if err = tx.InsertOrganization(d.Organization{ID: orgID, OwnerUserID: ownerID, Profile: profile, CreatedAt: now, UpdatedAt: now, Version: 1}); err != nil {
			return err
		}
		return tx.AppendEvent(d.Event{ID: eventID, OrganizationID: orgID, ActorID: "operator", TargetID: ownerID, Action: "organization.provisioned", At: now})
	})
}

func (s Service) SaveOrganization(ctx context.Context, p d.Principal, request, orgID string, profile d.Profile) error {
	if !validProfile(profile) {
		return d.ErrInvalid
	}
	return s.mutate(ctx, p, d.Event{ID: request, OrganizationID: orgID, TargetID: orgID, Action: "organization.updated"}, func(tx Transaction, _ d.User, org d.Organization, role d.Role, now time.Time) error {
		if !administrator(role) {
			return d.ErrDenied
		}
		org.Profile, org.UpdatedAt = profile, now
		return tx.UpdateOrganization(org)
	})
}

func (s Service) SaveWorkshop(ctx context.Context, p d.Principal, request, orgID, id string, profile d.Profile, create bool) error {
	if id == "" || !validProfile(profile) {
		return d.ErrInvalid
	}
	action := "workshop.updated"
	if create {
		action = "workshop.created"
	}
	return s.mutate(ctx, p, d.Event{ID: request, OrganizationID: orgID, WorkshopID: id, TargetID: id, Action: action}, func(tx Transaction, actor d.User, org d.Organization, role d.Role, now time.Time) error {
		workshop, err := tx.Workshop(org.ID, id)
		if create {
			if !administrator(role) {
				return d.ErrDenied
			}
			if err == nil {
				return d.ErrConflict
			}
			if !errors.Is(err, d.ErrNotFound) {
				return err
			}
			workshop = d.Workshop{ID: id, OrganizationID: org.ID, CreatedAt: now}
		} else {
			if err != nil {
				return err
			}
			effective := d.WorkshopRole(actor, org, workshop, false)
			if effective == "" {
				return d.ErrNotFound
			}
			if !administrator(effective) && effective != d.Manager {
				return d.ErrDenied
			}
		}
		workshop.Profile, workshop.UpdatedAt = profile, now
		return tx.SaveWorkshop(workshop)
	})
}

func (s Service) ArchiveWorkshop(ctx context.Context, p d.Principal, request, orgID, id string, archived bool) error {
	action := "workshop.restored"
	if archived {
		action = "workshop.archived"
	}
	return s.mutate(ctx, p, d.Event{ID: request, OrganizationID: orgID, WorkshopID: id, TargetID: id, Action: action}, func(tx Transaction, _ d.User, org d.Organization, role d.Role, now time.Time) error {
		if !administrator(role) {
			return d.ErrDenied
		}
		workshop, err := tx.Workshop(org.ID, id)
		if err != nil {
			return err
		}
		if workshop.Archived == archived {
			return d.ErrConflict
		}
		if archived {
			count, err := tx.ActiveWorkshopCount(org.ID)
			if err != nil {
				return err
			}
			if count <= 1 {
				return d.ErrConflict
			}
		}
		workshop.Archived, workshop.UpdatedAt = archived, now
		return tx.SaveWorkshop(workshop)
	})
}

func (s Service) Assign(ctx context.Context, p d.Principal, request, orgID, workshopID, targetID string, role d.Role, active bool) error {
	action := "membership.workshopRevoked"
	if active {
		action = "membership.assigned." + string(role)
	}
	return s.mutate(ctx, p, d.Event{ID: request, OrganizationID: orgID, WorkshopID: workshopID, TargetID: targetID, Action: action}, func(tx Transaction, actor d.User, org d.Organization, _ d.Role, now time.Time) error {
		workshop, err := tx.Workshop(org.ID, workshopID)
		if err != nil {
			return err
		}
		if d.WorkshopRole(actor, org, workshop, false) == "" {
			return d.ErrNotFound
		}
		user, err := tx.User(targetID)
		if err != nil {
			return err
		}
		if d.OrganizationRole(user, org) == "" {
			return d.ErrNotFound
		}
		if !d.MayAssign(actor, user, org, workshop, role) {
			return d.ErrDenied
		}
		parent, _ := user.Membership(org.ID)
		existing, present := parent.Assignment(workshopID)
		if !active && (!present || existing.Role != role) {
			return d.ErrNotFound
		}
		assignment := d.Assignment{WorkshopID: workshopID, Role: role, Active: active, UpdatedAt: now}
		replaced := false
		for i, item := range parent.Workshops {
			if item.WorkshopID == workshopID {
				parent.Workshops[i] = assignment
				replaced = true
				break
			}
		}
		if !replaced {
			if len(parent.Workshops) >= 100 {
				return d.ErrConflict
			}
			parent.Workshops = append(parent.Workshops, assignment)
		}
		parent.UpdatedAt = now
		return saveMembership(tx, user, parent)
	})
}

func saveMembership(tx Transaction, user d.User, parent d.Membership) error {
	for i, item := range user.Organizations {
		if item.OrganizationID == parent.OrganizationID {
			user.Organizations[i] = parent
			return tx.SaveUser(user)
		}
	}
	if len(user.Organizations) >= 100 {
		return d.ErrConflict
	}
	user.Organizations = append(user.Organizations, parent)
	return tx.SaveUser(user)
}

func (s Service) RevokeMember(ctx context.Context, p d.Principal, request, orgID, targetID string) error {
	return s.mutate(ctx, p, d.Event{ID: request, OrganizationID: orgID, TargetID: targetID, Action: "membership.organizationRevoked"}, func(tx Transaction, actor d.User, org d.Organization, role d.Role, now time.Time) error {
		if !administrator(role) || actor.ID == targetID {
			return d.ErrDenied
		}
		user, err := tx.User(targetID)
		if err != nil {
			return err
		}
		target := d.OrganizationRole(user, org)
		if target == "" {
			return d.ErrNotFound
		}
		if target == d.Owner || (target == d.Admin && role != d.Owner) {
			return d.ErrDenied
		}
		parent, _ := user.Membership(orgID)
		parent.Active, parent.UpdatedAt = false, now
		for i := range parent.Workshops {
			parent.Workshops[i].Active = false
			parent.Workshops[i].UpdatedAt = now
		}
		return saveMembership(tx, user, parent)
	})
}
