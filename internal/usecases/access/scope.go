package access

import (
	"context"
	"errors"
	policy "github.com/JoseMa39/motrail-backend-core/internal/domain/access"
	identity "github.com/JoseMa39/motrail-backend-core/internal/domain/identity"
	organizations "github.com/JoseMa39/motrail-backend-core/internal/domain/organizations"
	"strings"
	"time"
)

type Scope struct {
	Store Store
	Clock func() time.Time
}

func (s Scope) Now() time.Time {
	if s.Clock != nil {
		return s.Clock().UTC()
	}
	return time.Now().UTC()
}

func Actor(r Reader, p identity.Principal) (identity.User, error) {
	if p.UserID == "" {
		return identity.User{}, identity.ErrUnauthenticated
	}
	user, err := r.User(p.UserID)
	if errors.Is(err, identity.ErrNotFound) {
		return user, identity.ErrUnauthenticated
	}
	if err == nil && user.CredentialVersion != p.CredentialVersion {
		return identity.User{}, identity.ErrUnauthenticated
	}
	return user, err
}

func Organization(r Reader, id string, user identity.User) (organizations.Organization, identity.Role, error) {
	org, err := r.Organization(id)
	if err != nil {
		return org, "", err
	}
	role := policy.OrganizationRole(user, org)
	if role == "" {
		return org, "", identity.ErrNotFound
	}
	return org, role, nil
}

func Administrator(role identity.Role) bool { return role == identity.Owner || role == identity.Admin }

func ValidProfile(profile organizations.Profile) bool {
	return strings.TrimSpace(profile.Name) != "" && len(profile.Name) <= 100 &&
		len(profile.Email) <= 254 && len(profile.Address) <= 250 && len(profile.Logo) <= 250 &&
		len(profile.Phone) <= 50 && len(profile.TaxID) <= 50 && len(profile.LegalName) <= 250
}

func (s Scope) Mutate(ctx context.Context, p identity.Principal, event policy.Event, apply func(Transaction, identity.User, organizations.Organization, identity.Role, time.Time) error) error {
	if event.ID == "" || event.OrganizationID == "" {
		return identity.ErrInvalid
	}
	event.ActorID, event.At = p.UserID, s.Now()
	return s.Store.Write(ctx, func(tx Transaction) error {
		user, err := Actor(tx, p)
		if err != nil {
			return err
		}
		org, role, err := Organization(tx, event.OrganizationID, user)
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
			return identity.ErrConflict
		}
		if !errors.Is(err, identity.ErrNotFound) {
			return err
		}
		if err = apply(tx, user, org, role, event.At); err != nil {
			return err
		}
		return tx.AppendEvent(event)
	})
}

type Page[T any] struct {
	Items []T
	Next  string
}
type Workspace struct {
	OrganizationID, WorkshopID, Name, Location string
	Role                                       identity.Role
	Archived                                   bool
}

const PageSize = 50
