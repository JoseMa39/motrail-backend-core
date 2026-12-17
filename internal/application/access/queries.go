package access

import (
	"context"

	d "github.com/JoseMa39/motrail-backend-core/internal/domain/access"
)

type Page[T any] struct {
	Items []T
	Next  string
}
type Workspace struct {
	OrganizationID, WorkshopID, Name string
	Role                             d.Role
	Archived                         bool
}
type TeamMember struct {
	ID, Name string
	Role     d.Role
	Active   bool
}
type InvitationView struct {
	ID, Email, Status string
	Role              d.Role
}

const pageSize = 50

func (s Service) ListOrganizations(ctx context.Context, p d.Principal, after string) (page Page[Workspace], err error) {
	err = s.Store.Read(ctx, func(r Reader) error {
		page = Page[Workspace]{Items: []Workspace{}}
		user, err := actor(r, p)
		if err != nil {
			return err
		}
		orgs, err := r.Organizations(user, after, pageSize+1)
		if err != nil {
			return err
		}
		for _, org := range orgs {
			if len(page.Items) == pageSize {
				page.Next = page.Items[pageSize-1].OrganizationID
				break
			}
			page.Items = append(page.Items, Workspace{OrganizationID: org.ID, Name: org.Profile.Name, Role: d.OrganizationRole(user, org)})
		}
		return nil
	})
	return
}

func (s Service) ListWorkshops(ctx context.Context, p d.Principal, orgID, after string, historical bool) (page Page[Workspace], err error) {
	err = s.Store.Read(ctx, func(r Reader) error {
		page = Page[Workspace]{Items: []Workspace{}}
		user, err := actor(r, p)
		if err != nil {
			return err
		}
		org, _, err := organization(r, orgID, user)
		if err != nil {
			return err
		}
		for {
			workshops, err := r.Workshops(orgID, after, pageSize)
			if err != nil {
				return err
			}
			for _, workshop := range workshops {
				role := d.WorkshopRole(user, org, workshop, historical)
				if role == "" {
					continue
				}
				if len(page.Items) == pageSize {
					page.Next = page.Items[pageSize-1].WorkshopID
					return nil
				}
				page.Items = append(page.Items, Workspace{OrganizationID: orgID, WorkshopID: workshop.ID, Name: workshop.Profile.Name, Role: role, Archived: workshop.Archived})
			}
			if len(workshops) < pageSize {
				return nil
			}
			after = workshops[len(workshops)-1].ID
		}
	})
	return
}

func (s Service) OrganizationProfile(ctx context.Context, p d.Principal, orgID string) (profile d.Profile, err error) {
	err = s.Store.Read(ctx, func(r Reader) error {
		user, err := actor(r, p)
		if err != nil {
			return err
		}
		org, role, err := organization(r, orgID, user)
		if err != nil {
			return err
		}
		if !administrator(role) {
			return d.ErrDenied
		}
		profile = org.Profile
		return nil
	})
	return
}

func (s Service) WorkshopProfile(ctx context.Context, p d.Principal, orgID, id string) (profile d.Profile, err error) {
	err = s.Store.Read(ctx, func(r Reader) error {
		user, err := actor(r, p)
		if err != nil {
			return err
		}
		org, _, err := organization(r, orgID, user)
		if err != nil {
			return err
		}
		workshop, err := r.Workshop(orgID, id)
		if err != nil {
			return err
		}
		role := d.WorkshopRole(user, org, workshop, false)
		if role == "" {
			return d.ErrNotFound
		}
		if !administrator(role) && role != d.Manager {
			return d.ErrDenied
		}
		profile = d.EffectiveProfile(org, workshop)
		return nil
	})
	return
}

func (s Service) Team(ctx context.Context, p d.Principal, orgID, workshopID, after string) (page Page[TeamMember], err error) {
	err = s.Store.Read(ctx, func(r Reader) error {
		page = Page[TeamMember]{Items: []TeamMember{}}
		user, err := actor(r, p)
		if err != nil {
			return err
		}
		org, role, err := organization(r, orgID, user)
		if err != nil {
			return err
		}
		var workshop d.Workshop
		if workshopID != "" {
			workshop, err = r.Workshop(orgID, workshopID)
			if err != nil {
				return err
			}
			role = d.WorkshopRole(user, org, workshop, false)
			if role == "" {
				return d.ErrNotFound
			}
		}
		if !administrator(role) && role != d.Manager {
			return d.ErrDenied
		}
		for {
			users, err := r.Members(orgID, after, pageSize)
			if err != nil {
				return err
			}
			for _, target := range users {
				targetRole := d.OrganizationRole(target, org)
				active := targetRole != ""
				if workshopID == "" && targetRole == "" {
					parent, _ := target.Membership(orgID)
					targetRole = parent.Role
				}
				if workshopID != "" && targetRole == d.Member {
					if role == d.Manager && target.ID == user.ID {
						continue
					}
					parent, _ := target.Membership(orgID)
					assignment, assigned := parent.Assignment(workshopID)
					if assigned {
						if role == d.Manager && assignment.Role == d.Manager {
							continue
						}
						targetRole = assignment.Role
					} else if role != d.Manager {
						continue
					}
				} else if workshopID != "" && (role == d.Manager || !active) {
					continue
				}
				if len(page.Items) == pageSize {
					page.Next = page.Items[pageSize-1].ID
					return nil
				}
				page.Items = append(page.Items, TeamMember{ID: target.ID, Name: target.Name, Role: targetRole, Active: active})
			}
			if len(users) < pageSize {
				return nil
			}
			after = users[len(users)-1].ID
		}
	})
	return
}

func (s Service) ListInvitations(ctx context.Context, p d.Principal, orgID, after string) (page Page[InvitationView], err error) {
	err = s.Store.Read(ctx, func(r Reader) error {
		page = Page[InvitationView]{Items: []InvitationView{}}
		user, err := actor(r, p)
		if err != nil {
			return err
		}
		_, role, err := organization(r, orgID, user)
		if err != nil {
			return err
		}
		if !administrator(role) {
			return d.ErrDenied
		}
		items, err := r.Invitations(orgID, after, pageSize+1)
		if err != nil {
			return err
		}
		for _, invite := range items {
			if len(page.Items) == pageSize {
				page.Next = page.Items[pageSize-1].ID
				break
			}
			status := invite.Status
			if status == "pending" && !s.now().Before(invite.ExpiresAt) {
				status = "expired"
			}
			page.Items = append(page.Items, InvitationView{ID: invite.ID, Email: invite.Email, Status: status, Role: invite.Role})
		}
		return nil
	})
	return
}

func (s Service) CheckWorkspace(ctx context.Context, p d.Principal, orgID, id string, historical bool) (workspace Workspace, err error) {
	err = s.Store.Read(ctx, func(r Reader) error {
		user, err := actor(r, p)
		if err != nil {
			return err
		}
		org, _, err := organization(r, orgID, user)
		if err != nil {
			return err
		}
		workshop, err := r.Workshop(orgID, id)
		if err != nil {
			return err
		}
		role := d.WorkshopRole(user, org, workshop, historical)
		if role == "" {
			return d.ErrNotFound
		}
		workspace = Workspace{OrganizationID: orgID, WorkshopID: id, Name: workshop.Profile.Name, Role: role, Archived: workshop.Archived}
		return nil
	})
	return
}
