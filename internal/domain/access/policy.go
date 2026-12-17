package access

import (
	identity "github.com/JoseMa39/motrail-backend-core/internal/domain/identity"
	organizations "github.com/JoseMa39/motrail-backend-core/internal/domain/organizations"
	workshops "github.com/JoseMa39/motrail-backend-core/internal/domain/workshops"
	"time"
)

type Event struct {
	ID, OrganizationID, WorkshopID, ActorID, Action, TargetID string
	At                                                        time.Time
}

func OrganizationRole(user identity.User, org organizations.Organization) identity.Role {
	if user.ID == "" {
		return ""
	}
	if user.ID == org.OwnerUserID {
		return identity.Owner
	}
	if parent, active := user.Membership(org.ID); active && (parent.Role == identity.Admin || parent.Role == identity.Member) {
		return parent.Role
	}
	return ""
}

func WorkshopRole(user identity.User, org organizations.Organization, workshop workshops.Workshop, historical bool) identity.Role {
	if workshop.ID == "" || workshop.OrganizationID != org.ID || workshop.Archived != historical {
		return ""
	}
	role := OrganizationRole(user, org)
	if role == identity.Owner || role == identity.Admin {
		return role
	}
	if role != identity.Member {
		return ""
	}
	parent, _ := user.Membership(org.ID)
	assignment, active := parent.Assignment(workshop.ID)
	if active && identity.ValidWorkshopRole(assignment.Role) && (!historical || assignment.Role == identity.Manager) {
		return assignment.Role
	}
	return ""
}

func MayAssign(actor, target identity.User, org organizations.Organization, workshop workshops.Workshop, next identity.Role) bool {
	if actor.ID == target.ID || OrganizationRole(target, org) != identity.Member || !identity.ValidWorkshopRole(next) {
		return false
	}
	switch WorkshopRole(actor, org, workshop, false) {
	case identity.Owner, identity.Admin:
		return true
	case identity.Manager:
		parent, _ := target.Membership(org.ID)
		current, active := parent.Assignment(workshop.ID)
		return next != identity.Manager && (!active || current.Role != identity.Manager)
	default:
		return false
	}
}
