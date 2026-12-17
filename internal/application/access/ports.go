package access

import (
	"context"
	policy "github.com/JoseMa39/motrail-backend-core/internal/domain/access"
	identity "github.com/JoseMa39/motrail-backend-core/internal/domain/identity"
	organizations "github.com/JoseMa39/motrail-backend-core/internal/domain/organizations"
	workshops "github.com/JoseMa39/motrail-backend-core/internal/domain/workshops"
)

type PrincipalSource interface {
	Resolve(context.Context) (identity.Principal, error)
}

type Store interface {
	Read(context.Context, func(Reader) error) error
	Write(context.Context, func(Transaction) error) error
}

type Reader interface {
	User(string) (identity.User, error)
	Organization(string) (organizations.Organization, error)
	Workshop(string, string) (workshops.Workshop, error)
	Organizations(identity.User, string, int) ([]organizations.Organization, error)
	Workshops(string, string, int) ([]workshops.Workshop, error)
	Members(string, string, int) ([]identity.User, error)
	Invitations(string, string, int) ([]identity.Invitation, error)
	Invitation(string, string) (identity.Invitation, error)
	PendingInvitation(string, string) (identity.Invitation, error)
	UserByEmail(string) (identity.User, error)
}

type Transaction interface {
	Reader
	LockOrganization(string) error
	LockUser(identity.User) error
	InsertOrganization(organizations.Organization) error
	UpdateOrganization(organizations.Organization) error
	SaveWorkshop(workshops.Workshop) error
	ActiveWorkshopCount(string) (int64, error)
	SaveUser(identity.User) error
	SaveInvitation(identity.Invitation) error
	AppendEvent(policy.Event) error
	Event(string) (policy.Event, error)
}
