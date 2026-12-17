package identity

import (
	"context"
	policy "github.com/JoseMa39/motrail-backend-core/internal/domain/access"
	domain "github.com/JoseMa39/motrail-backend-core/internal/domain/identity"
	organizations "github.com/JoseMa39/motrail-backend-core/internal/domain/organizations"
	workshops "github.com/JoseMa39/motrail-backend-core/internal/domain/workshops"
	"github.com/JoseMa39/motrail-backend-core/internal/usecases/access"
	"strings"
	"time"
)

type Service struct{ access.Scope }
type TeamMember struct {
	ID, Name         string
	OrganizationRole domain.Role
	Role             domain.Role
	Active           bool
}
type InvitationView struct {
	ID        string      `json:"id"`
	Email     string      `json:"email"`
	Status    string      `json:"status"`
	Role      domain.Role `json:"role"`
	ExpiresAt time.Time   `json:"expiresAt"`
}

func (s Service) Assign(ctx context.Context, p domain.Principal, request, orgID, workshopID, targetID string, role domain.Role, active bool) error {
	action := "membership.workshopRevoked"
	if active {
		action = "membership.assigned." + string(role)
	}
	return s.Mutate(ctx, p, policy.Event{ID: request, OrganizationID: orgID, WorkshopID: workshopID, TargetID: targetID, Action: action}, func(tx access.Transaction, actor domain.User, org organizations.Organization, _ domain.Role, now time.Time) error {
		workshop, err := tx.Workshop(org.ID, workshopID)
		if err != nil {
			return err
		}
		if policy.WorkshopRole(actor, org, workshop, false) == "" {
			return domain.ErrNotFound
		}
		user, err := tx.User(targetID)
		if err != nil {
			return err
		}
		if policy.OrganizationRole(user, org) == "" {
			return domain.ErrNotFound
		}
		if !policy.MayAssign(actor, user, org, workshop, role) {
			return domain.ErrDenied
		}
		parent, _ := user.Membership(org.ID)
		existing, present := parent.Assignment(workshopID)
		if !active && (!present || existing.Role != role) {
			return domain.ErrNotFound
		}
		assignment := domain.Assignment{WorkshopID: workshopID, Role: role, Active: active, UpdatedAt: now}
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
				return domain.ErrConflict
			}
			parent.Workshops = append(parent.Workshops, assignment)
		}
		parent.UpdatedAt = now
		return saveMembership(tx, user, parent)
	})
}

func saveMembership(tx access.Transaction, user domain.User, parent domain.Membership) error {
	for i, item := range user.Organizations {
		if item.OrganizationID == parent.OrganizationID {
			user.Organizations[i] = parent
			return tx.SaveUser(user)
		}
	}
	if len(user.Organizations) >= 100 {
		return domain.ErrConflict
	}
	user.Organizations = append(user.Organizations, parent)
	return tx.SaveUser(user)
}

func (s Service) RevokeMember(ctx context.Context, p domain.Principal, request, orgID, targetID string) error {
	return s.Mutate(ctx, p, policy.Event{ID: request, OrganizationID: orgID, TargetID: targetID, Action: "membership.organizationRevoked"}, func(tx access.Transaction, actor domain.User, org organizations.Organization, role domain.Role, now time.Time) error {
		if !access.Administrator(role) || actor.ID == targetID {
			return domain.ErrDenied
		}
		user, err := tx.User(targetID)
		if err != nil {
			return err
		}
		target := policy.OrganizationRole(user, org)
		if target == "" {
			return domain.ErrNotFound
		}
		if target == domain.Owner || (target == domain.Admin && role != domain.Owner) {
			return domain.ErrDenied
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
func (s Service) Team(ctx context.Context, p domain.Principal, orgID, workshopID, after string) (page access.Page[TeamMember], err error) {
	err = s.Store.Read(ctx, func(r access.Reader) error {
		page = access.Page[TeamMember]{Items: []TeamMember{}}
		user, err := access.Actor(r, p)
		if err != nil {
			return err
		}
		org, role, err := access.Organization(r, orgID, user)
		if err != nil {
			return err
		}
		var workshop workshops.Workshop
		if workshopID != "" {
			workshop, err = r.Workshop(orgID, workshopID)
			if err != nil {
				return err
			}
			role = policy.WorkshopRole(user, org, workshop, false)
			if role == "" {
				return domain.ErrNotFound
			}
		}
		if !access.Administrator(role) && role != domain.Manager {
			return domain.ErrDenied
		}
		for {
			users, err := r.Members(orgID, after, access.PageSize)
			if err != nil {
				return err
			}
			for _, target := range users {
				targetRole := policy.OrganizationRole(target, org)
				organizationRole := targetRole
				active := targetRole != ""
				if workshopID == "" && targetRole == "" {
					parent, _ := target.Membership(orgID)
					targetRole = parent.Role
					organizationRole = targetRole
				}
				if workshopID != "" && targetRole == domain.Member {
					if role == domain.Manager && target.ID == user.ID {
						continue
					}
					parent, _ := target.Membership(orgID)
					assignment, assigned := parent.Assignment(workshopID)
					if assigned {
						if role == domain.Manager && assignment.Role == domain.Manager {
							continue
						}
						targetRole = assignment.Role
					} else if role != domain.Manager {
						continue
					}
				} else if workshopID != "" && (role == domain.Manager || !active) {
					continue
				}
				if len(page.Items) == access.PageSize {
					page.Next = page.Items[access.PageSize-1].ID
					return nil
				}
				name := strings.TrimSpace(target.Name)
				if name == "" {
					name = target.Email
				}
				page.Items = append(page.Items, TeamMember{ID: target.ID, Name: name, Role: targetRole, OrganizationRole: organizationRole, Active: active})
			}
			if len(users) < access.PageSize {
				return nil
			}
			after = users[len(users)-1].ID
		}
	})
	return
}

func (s Service) ListInvitations(ctx context.Context, p domain.Principal, orgID, after string) (page access.Page[InvitationView], err error) {
	err = s.Store.Read(ctx, func(r access.Reader) error {
		page = access.Page[InvitationView]{Items: []InvitationView{}}
		user, err := access.Actor(r, p)
		if err != nil {
			return err
		}
		_, role, err := access.Organization(r, orgID, user)
		if err != nil {
			return err
		}
		if !access.Administrator(role) {
			return domain.ErrDenied
		}
		items, err := r.Invitations(orgID, after, access.PageSize+1)
		if err != nil {
			return err
		}
		for _, invite := range items {
			if len(page.Items) == access.PageSize {
				page.Next = page.Items[access.PageSize-1].ID
				break
			}
			status := invite.Status
			if status == "pending" && !s.Now().Before(invite.ExpiresAt) {
				status = "expired"
			}
			page.Items = append(page.Items, InvitationView{ID: invite.ID, Email: invite.Email, Status: status, Role: invite.Role, ExpiresAt: invite.ExpiresAt})
		}
		return nil
	})
	return
}
