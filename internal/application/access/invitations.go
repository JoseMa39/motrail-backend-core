package access

import (
	"context"
	"errors"
	"time"

	d "github.com/JoseMa39/motrail-backend-core/internal/domain/access"
)

func mayInvite(actor, role d.Role) bool {
	return administrator(actor) && (role == d.Member || (role == d.Admin && actor == d.Owner))
}

func validateAssignments(r Reader, orgID string, role d.Role, input []d.Assignment) error {
	if role == d.Admin && len(input) == 0 {
		return nil
	}
	if role != d.Member || len(input) == 0 || len(input) > 100 {
		return d.ErrInvalid
	}
	seen := make(map[string]bool, len(input))
	for _, assignment := range input {
		if seen[assignment.WorkshopID] || !d.ValidWorkshopRole(assignment.Role) {
			return d.ErrInvalid
		}
		workshop, err := r.Workshop(orgID, assignment.WorkshopID)
		if err != nil {
			return err
		}
		if workshop.Archived {
			return d.ErrConflict
		}
		seen[assignment.WorkshopID] = true
	}
	return nil
}

func (s Service) Invite(ctx context.Context, p d.Principal, request, orgID, id, email string, role d.Role, assignments []d.Assignment) error {
	normalized, err := d.NormalizeEmail(email)
	if err != nil || id == "" {
		return d.ErrInvalid
	}
	return s.mutate(ctx, p, d.Event{ID: request, OrganizationID: orgID, TargetID: id, Action: "invitation.created"}, func(tx Transaction, actor d.User, org d.Organization, actorRole d.Role, now time.Time) error {
		if !mayInvite(actorRole, role) {
			return d.ErrDenied
		}
		if err := validateAssignments(tx, org.ID, role, assignments); err != nil {
			return err
		}
		if user, err := tx.UserByEmail(normalized); err == nil {
			if d.OrganizationRole(user, org) != "" {
				return d.ErrConflict
			}
		} else if !errors.Is(err, d.ErrNotFound) {
			return err
		}
		if _, err := tx.Invitation(org.ID, id); err == nil {
			return d.ErrConflict
		} else if !errors.Is(err, d.ErrNotFound) {
			return err
		}
		pending, err := tx.PendingInvitation(org.ID, normalized)
		if err == nil {
			if now.Before(pending.ExpiresAt) {
				return d.ErrConflict
			}
			pending.Status, pending.UpdatedAt = "expired", now
			if err = tx.SaveInvitation(pending); err != nil {
				return err
			}
		} else if !errors.Is(err, d.ErrNotFound) {
			return err
		}
		scoped := make([]d.Assignment, 0, len(assignments))
		for _, assignment := range assignments {
			scoped = append(scoped, d.Assignment{WorkshopID: assignment.WorkshopID, Role: assignment.Role})
		}
		return tx.SaveInvitation(d.Invitation{ID: id, OrganizationID: org.ID, Email: normalized, InviterID: actor.ID, Status: "pending", Role: role, Assignments: scoped, CreatedAt: now, UpdatedAt: now, ExpiresAt: now.Add(7 * 24 * time.Hour)})
	})
}

func (s Service) RevokeInvitation(ctx context.Context, p d.Principal, request, orgID, id string) error {
	return s.mutate(ctx, p, d.Event{ID: request, OrganizationID: orgID, TargetID: id, Action: "invitation.revoked"}, func(tx Transaction, _ d.User, org d.Organization, role d.Role, now time.Time) error {
		if !administrator(role) {
			return d.ErrDenied
		}
		invite, err := tx.Invitation(org.ID, id)
		if err != nil {
			return err
		}
		if !mayInvite(role, invite.Role) {
			return d.ErrDenied
		}
		if invite.Status != "pending" || !now.Before(invite.ExpiresAt) {
			return d.ErrConflict
		}
		invite.Status, invite.UpdatedAt = "revoked", now
		return tx.SaveInvitation(invite)
	})
}

func (s Service) AcceptInvitation(ctx context.Context, p d.Principal, request, orgID, id string) error {
	email, err := d.NormalizeEmail(p.VerifiedEmail)
	if p.UserID == "" || err != nil {
		return d.ErrUnauthenticated
	}
	if request == "" || orgID == "" || id == "" {
		return d.ErrInvalid
	}
	now := s.now()
	return s.Store.Write(ctx, func(tx Transaction) error {
		invite, err := tx.Invitation(orgID, id)
		if err != nil {
			return err
		}
		if invite.Email != email {
			return d.ErrNotFound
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
			return d.ErrConflict
		}
		if !errors.Is(err, d.ErrNotFound) {
			return err
		}
		if invite.Status != "pending" || !now.Before(invite.ExpiresAt) {
			return d.ErrConflict
		}
		inviter, err := tx.User(invite.InviterID)
		if err != nil {
			return err
		}
		if !mayInvite(d.OrganizationRole(inviter, org), invite.Role) {
			return d.ErrDenied
		}
		if err = validateAssignments(tx, orgID, invite.Role, invite.Assignments); err != nil {
			return err
		}
		recipient, err := tx.User(p.UserID)
		if errors.Is(err, d.ErrNotFound) {
			recipient = d.User{ID: p.UserID, Email: email, Verified: true}
		} else if err != nil {
			return err
		}
		if recipient.Email != email || d.OrganizationRole(recipient, org) != "" {
			return d.ErrConflict
		}
		parent := d.Membership{OrganizationID: orgID, Role: invite.Role, Active: true, UpdatedAt: now}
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
		return tx.AppendEvent(d.Event{ID: request, OrganizationID: orgID, ActorID: p.UserID, TargetID: id, Action: "invitation.accepted", At: now})
	})
}
