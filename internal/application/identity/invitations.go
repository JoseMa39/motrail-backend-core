package identity

import (
	"context"
	"errors"
	"github.com/JoseMa39/motrail-backend-core/internal/application/access"
	policy "github.com/JoseMa39/motrail-backend-core/internal/domain/access"
	domain "github.com/JoseMa39/motrail-backend-core/internal/domain/identity"
	organizations "github.com/JoseMa39/motrail-backend-core/internal/domain/organizations"
	"time"
)

func mayInvite(actor, role domain.Role) bool {
	return access.Administrator(actor) && (role == domain.Member || (role == domain.Admin && actor == domain.Owner))
}

func validateAssignments(r access.Reader, orgID string, role domain.Role, input []domain.Assignment) error {
	if role == domain.Admin && len(input) == 0 {
		return nil
	}
	if role != domain.Member || len(input) == 0 || len(input) > 100 {
		return domain.ErrInvalid
	}
	seen := make(map[string]bool, len(input))
	for _, assignment := range input {
		if seen[assignment.WorkshopID] || !domain.ValidWorkshopRole(assignment.Role) {
			return domain.ErrInvalid
		}
		workshop, err := r.Workshop(orgID, assignment.WorkshopID)
		if err != nil {
			return err
		}
		if workshop.Archived {
			return domain.ErrConflict
		}
		seen[assignment.WorkshopID] = true
	}
	return nil
}

func (s Service) Invite(ctx context.Context, p domain.Principal, request, orgID, id, email string, role domain.Role, assignments []domain.Assignment) error {
	normalized, err := domain.NormalizeEmail(email)
	if err != nil || id == "" {
		return domain.ErrInvalid
	}
	return s.Mutate(ctx, p, policy.Event{ID: request, OrganizationID: orgID, TargetID: id, Action: "invitation.created"}, func(tx access.Transaction, actor domain.User, org organizations.Organization, actorRole domain.Role, now time.Time) error {
		if !mayInvite(actorRole, role) {
			return domain.ErrDenied
		}
		if err := validateAssignments(tx, org.ID, role, assignments); err != nil {
			return err
		}
		if user, err := tx.UserByEmail(normalized); err == nil {
			if policy.OrganizationRole(user, org) != "" {
				return domain.ErrConflict
			}
		} else if !errors.Is(err, domain.ErrNotFound) {
			return err
		}
		if _, err := tx.Invitation(org.ID, id); err == nil {
			return domain.ErrConflict
		} else if !errors.Is(err, domain.ErrNotFound) {
			return err
		}
		pending, err := tx.PendingInvitation(org.ID, normalized)
		if err == nil {
			if now.Before(pending.ExpiresAt) {
				return domain.ErrConflict
			}
			pending.Status, pending.UpdatedAt = "expired", now
			if err = tx.SaveInvitation(pending); err != nil {
				return err
			}
		} else if !errors.Is(err, domain.ErrNotFound) {
			return err
		}
		scoped := make([]domain.Assignment, 0, len(assignments))
		for _, assignment := range assignments {
			scoped = append(scoped, domain.Assignment{WorkshopID: assignment.WorkshopID, Role: assignment.Role})
		}
		return tx.SaveInvitation(domain.Invitation{ID: id, OrganizationID: org.ID, Email: normalized, InviterID: actor.ID, Status: "pending", Role: role, Assignments: scoped, CreatedAt: now, UpdatedAt: now, ExpiresAt: now.Add(7 * 24 * time.Hour)})
	})
}

func (s Service) RevokeInvitation(ctx context.Context, p domain.Principal, request, orgID, id string) error {
	return s.Mutate(ctx, p, policy.Event{ID: request, OrganizationID: orgID, TargetID: id, Action: "invitation.revoked"}, func(tx access.Transaction, _ domain.User, org organizations.Organization, role domain.Role, now time.Time) error {
		if !access.Administrator(role) {
			return domain.ErrDenied
		}
		invite, err := tx.Invitation(org.ID, id)
		if err != nil {
			return err
		}
		if !mayInvite(role, invite.Role) {
			return domain.ErrDenied
		}
		if invite.Status != "pending" || !now.Before(invite.ExpiresAt) {
			return domain.ErrConflict
		}
		invite.Status, invite.UpdatedAt = "revoked", now
		return tx.SaveInvitation(invite)
	})
}

func (s Service) AcceptInvitation(ctx context.Context, p domain.Principal, request, orgID, id string) error {
	email, err := domain.NormalizeEmail(p.VerifiedEmail)
	if p.UserID == "" || err != nil {
		return domain.ErrUnauthenticated
	}
	if request == "" || orgID == "" || id == "" {
		return domain.ErrInvalid
	}
	now := s.Now()
	return s.Store.Write(ctx, func(tx access.Transaction) error {
		invite, err := tx.Invitation(orgID, id)
		if err != nil {
			return err
		}
		if invite.Email != email {
			return domain.ErrNotFound
		}
		org, err := tx.Organization(orgID)
		if err != nil {
			return err
		}
		if err = tx.LockOrganization(orgID); err != nil {
			return err
		}
		prior, err := tx.Event(request)
		if err == nil {
			if prior.Action == "invitation.accepted" && prior.ActorID == p.UserID && prior.OrganizationID == orgID && prior.TargetID == id {
				return nil
			}
			return domain.ErrConflict
		}
		if !errors.Is(err, domain.ErrNotFound) {
			return err
		}
		if invite.Status != "pending" || !now.Before(invite.ExpiresAt) {
			return domain.ErrConflict
		}
		inviter, err := tx.User(invite.InviterID)
		if err != nil {
			return err
		}
		if !mayInvite(policy.OrganizationRole(inviter, org), invite.Role) {
			return domain.ErrDenied
		}
		if err = validateAssignments(tx, orgID, invite.Role, invite.Assignments); err != nil {
			return err
		}
		recipient, err := tx.User(p.UserID)
		if errors.Is(err, domain.ErrNotFound) {
			recipient = domain.User{ID: p.UserID, Email: email, Verified: true}
		} else if err != nil {
			return err
		}
		if recipient.Email != email || policy.OrganizationRole(recipient, org) != "" {
			return domain.ErrConflict
		}
		parent := domain.Membership{OrganizationID: orgID, Role: invite.Role, Active: true, UpdatedAt: now}
		for _, assignment := range invite.Assignments {
			assignment.Active, assignment.UpdatedAt = true, now
			parent.Workshops = append(parent.Workshops, assignment)
		}
		recipient.Verified = true
		if err = saveMembership(tx, recipient, parent); err != nil {
			return err
		}
		invite.Status, invite.AcceptedUserID, invite.UpdatedAt = "accepted", p.UserID, now
		if err = tx.SaveInvitation(invite); err != nil {
			return err
		}
		return tx.AppendEvent(policy.Event{ID: request, OrganizationID: orgID, ActorID: p.UserID, TargetID: id, Action: "invitation.accepted", At: now})
	})
}
