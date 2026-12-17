package access

import (
	"context"
	d "github.com/JoseMa39/motrail-backend-core/internal/domain/access"
)

type PrincipalSource interface {
	Resolve(context.Context) (d.Principal, error)
}

type Store interface {
	Read(context.Context, func(Reader) error) error
	Write(context.Context, func(Transaction) error) error
}

type Reader interface {
	User(string) (d.User, error)
	Organization(string) (d.Organization, error)
	Workshop(string, string) (d.Workshop, error)
	Organizations(d.User, string, int) ([]d.Organization, error)
	Workshops(string, string, int) ([]d.Workshop, error)
	Members(string, string, int) ([]d.User, error)
	Invitations(string, string, int) ([]d.Invitation, error)
	Invitation(string, string) (d.Invitation, error)
	PendingInvitation(string, string) (d.Invitation, error)
	UserByEmail(string) (d.User, error)
}

type Transaction interface {
	Reader
	LockOrganization(string) error
	LockUser(d.User) error
	InsertOrganization(d.Organization) error
	UpdateOrganization(d.Organization) error
	SaveWorkshop(d.Workshop) error
	ActiveWorkshopCount(string) (int64, error)
	SaveUser(d.User) error
	SaveInvitation(d.Invitation) error
	AppendEvent(d.Event) error
	Event(string) (d.Event, error)
}
