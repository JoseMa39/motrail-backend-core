package identity

import (
	"context"
	"time"

	domain "github.com/JoseMa39/motrail-backend-core/internal/domain/identity"
	"github.com/JoseMa39/motrail-backend-core/internal/usecases/access"
)

type InvitationDetails struct {
	OrganizationID string               `json:"organizationId"`
	Organization   string               `json:"organization"`
	Role           domain.Role          `json:"role"`
	Status         string               `json:"status"`
	ExpiresAt      time.Time            `json:"expiresAt"`
	Workshops      []InvitationWorkshop `json:"workshops"`
}
type InvitationWorkshop struct {
	ID   string      `json:"id"`
	Name string      `json:"name"`
	Role domain.Role `json:"role"`
}

func (s Service) InvitationDetails(ctx context.Context, p domain.Principal, orgID, id string) (details InvitationDetails, err error) {
	err = s.Store.Read(ctx, func(r access.Reader) error {
		invite, err := r.Invitation(orgID, id)
		if err != nil {
			return err
		}
		if p.VerifiedEmail != invite.Email {
			return domain.ErrNotFound
		}
		org, err := r.Organization(orgID)
		if err != nil {
			return err
		}
		status := invite.Status
		if status == "pending" && !s.Now().Before(invite.ExpiresAt) {
			status = "expired"
		}
		if status == "accepted" && invite.AcceptedUserID != p.UserID {
			return domain.ErrNotFound
		}
		details = InvitationDetails{OrganizationID: orgID, Organization: org.Profile.Name, Role: invite.Role, Status: status, ExpiresAt: invite.ExpiresAt, Workshops: []InvitationWorkshop{}}
		for _, assignment := range invite.Assignments {
			workshop, err := r.Workshop(orgID, assignment.WorkshopID)
			if err != nil {
				return err
			}
			details.Workshops = append(details.Workshops, InvitationWorkshop{ID: workshop.ID, Name: workshop.Profile.Name, Role: assignment.Role})
		}
		return nil
	})
	return
}

func (s Service) PendingDelivery(ctx context.Context, p domain.Principal, orgID, id string) (invite domain.Invitation, err error) {
	err = s.Store.Read(ctx, func(r access.Reader) error {
		actor, err := access.Actor(r, p)
		if err != nil {
			return err
		}
		_, role, err := access.Organization(r, orgID, actor)
		if err != nil {
			return err
		}
		invite, err = r.Invitation(orgID, id)
		if err != nil {
			return err
		}
		if !mayInvite(role, invite.Role) || invite.InviterID != actor.ID {
			return domain.ErrDenied
		}
		if invite.Status != "pending" || !s.Now().Before(invite.ExpiresAt) {
			return domain.ErrConflict
		}
		return nil
	})
	return
}
