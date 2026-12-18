package identity

import (
	"net/mail"
	"strings"
	"time"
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

type Principal struct {
	UserID, VerifiedEmail string
	CredentialVersion     int64
}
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
	ID, Name, Email   string
	Verified          bool
	Phone, BirthDate  string
	CredentialVersion int64
	PasswordHash      string `json:"-"`
	Organizations     []Membership
	Version           int64
}
type Invitation struct {
	ID, OrganizationID, Email, InviterID, Status, AcceptedUserID string
	Role                                                         Role
	Assignments                                                  []Assignment
	CreatedAt, ExpiresAt, UpdatedAt                              time.Time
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

func ValidWorkshopRole(role Role) bool {
	return role == Manager || role == Mechanic || role == Receptionist || role == Viewer
}
