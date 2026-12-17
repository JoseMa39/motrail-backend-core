package access

import (
	"errors"
	"net/mail"
	"strings"
	"time"
)

var (
	ErrUnauthenticated = errors.New("unauthenticated")
	ErrDenied          = errors.New("access denied")
	ErrNotFound        = errors.New("resource not found")
	ErrInvalid         = errors.New("invalid input")
	ErrConflict        = errors.New("conflict")
)

type Role string

const (
	Owner        Role = "owner"
	Admin        Role = "admin"
	Member       Role = "member"
	Manager      Role = "manager"
	Mechanic     Role = "mechanic"
	Receptionist Role = "receptionist"
	Viewer       Role = "viewer"
)

type Principal struct{ UserID, VerifiedEmail string }
type Assignment struct {
	WorkshopID string
	Role       Role
	Active     bool
	UpdatedAt  time.Time
}
type Membership struct {
	OrganizationID string
	Role           Role
	Active         bool
	Workshops      []Assignment
	UpdatedAt      time.Time
}
type User struct {
	ID, Name, Email string
	Verified        bool
	Organizations   []Membership
	Version         int64
}
type Profile struct{ Name, LegalName, TaxID, Email, Phone, Address, Logo string }
type Organization struct {
	ID, OwnerUserID      string
	Profile              Profile
	Version              int64
	CreatedAt, UpdatedAt time.Time
}
type Workshop struct {
	ID, OrganizationID   string
	Profile              Profile
	Archived             bool
	CreatedAt, UpdatedAt time.Time
}
type Invitation struct {
	ID, OrganizationID, Email, InviterID, Status, AcceptedUserID string
	Role                                                         Role
	Assignments                                                  []Assignment
	CreatedAt, ExpiresAt, UpdatedAt                              time.Time
}
type Event struct {
	ID, OrganizationID, WorkshopID, ActorID, Action, TargetID string
	At                                                        time.Time
}

func NormalizeEmail(input string) (string, error) {
	email := strings.ToLower(strings.TrimSpace(input))
	address, err := mail.ParseAddress(email)
	if err != nil || len(email) > 254 || address.Address != email {
		return "", ErrInvalid
	}
	return email, nil
}

func (user User) Membership(orgID string) (Membership, bool) {
	for _, membership := range user.Organizations {
		if membership.OrganizationID == orgID {
			return membership, membership.Active
		}
	}
	return Membership{}, false
}

func (membership Membership) Assignment(workshopID string) (Assignment, bool) {
	for _, assignment := range membership.Workshops {
		if assignment.WorkshopID == workshopID {
			return assignment, assignment.Active
		}
	}
	return Assignment{}, false
}

func OrganizationRole(user User, org Organization) Role {
	if user.ID == "" {
		return ""
	}
	if user.ID == org.OwnerUserID {
		return Owner
	}
	if parent, active := user.Membership(org.ID); active && (parent.Role == Admin || parent.Role == Member) {
		return parent.Role
	}
	return ""
}

func WorkshopRole(user User, org Organization, workshop Workshop, historical bool) Role {
	if workshop.ID == "" || workshop.OrganizationID != org.ID || workshop.Archived != historical {
		return ""
	}
	role := OrganizationRole(user, org)
	if role == Owner || role == Admin {
		return role
	}
	if role != Member {
		return ""
	}
	parent, _ := user.Membership(org.ID)
	assignment, active := parent.Assignment(workshop.ID)
	if active && ValidWorkshopRole(assignment.Role) && (!historical || assignment.Role == Manager) {
		return assignment.Role
	}
	return ""
}

func ValidWorkshopRole(role Role) bool {
	return role == Manager || role == Mechanic || role == Receptionist || role == Viewer
}

func MayAssign(actor, target User, org Organization, workshop Workshop, next Role) bool {
	if actor.ID == target.ID || OrganizationRole(target, org) != Member || !ValidWorkshopRole(next) {
		return false
	}
	switch WorkshopRole(actor, org, workshop, false) {
	case Owner, Admin:
		return true
	case Manager:
		parent, _ := target.Membership(org.ID)
		current, active := parent.Assignment(workshop.ID)
		return next != Manager && (!active || current.Role != Manager)
	default:
		return false
	}
}

func EffectiveProfile(org Organization, workshop Workshop) Profile {
	profile := workshop.Profile
	defaults := org.Profile
	for _, pair := range []struct {
		field    *string
		fallback string
	}{
		{&profile.LegalName, defaults.LegalName}, {&profile.TaxID, defaults.TaxID}, {&profile.Email, defaults.Email},
		{&profile.Phone, defaults.Phone}, {&profile.Address, defaults.Address}, {&profile.Logo, defaults.Logo},
	} {
		if *pair.field == "" {
			*pair.field = pair.fallback
		}
	}
	return profile
}
