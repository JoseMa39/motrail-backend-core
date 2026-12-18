package http

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/url"
	"regexp"
	"strings"

	d "github.com/JoseMa39/motrail-backend-core/internal/domain/identity"
	org "github.com/JoseMa39/motrail-backend-core/internal/domain/organizations"
	"github.com/JoseMa39/motrail-backend-core/internal/usecases/workshops"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type InvitationMail interface {
	SendInvitation(context.Context, string, string) error
}

var invitationIdentifier = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,100}$`)

func invitationPath(org, id string) string {
	return "/invitations/accept?" + (url.Values{"organizationId": {org}, "invitationId": {id}}).Encode()
}
func invitationContinuation(value string) string {
	if len(value) > 512 {
		return ""
	}
	u, err := url.Parse(value)
	if err != nil || u.IsAbs() || u.Host != "" || u.Path != "/invitations/accept" || u.Fragment != "" {
		return ""
	}
	org, id := u.Query().Get("organizationId"), u.Query().Get("invitationId")
	if !invitationIdentifier.MatchString(org) || !invitationIdentifier.MatchString(id) {
		return ""
	}
	return invitationPath(org, id)
}
func withContinuation(path, value string) string {
	if value == "" {
		return path
	}
	u, _ := url.Parse(path)
	query := u.Query()
	query.Set("returnTo", value)
	u.RawQuery = query.Encode()
	return u.String()
}
func (a AuthRoutes) inviteRoutes(group *gin.RouterGroup, limit gin.HandlerFunc) {
	group.GET("/organizations/:organizationId/workshops", a.listWorkshops)
	group.GET("/organizations/:organizationId/team", a.team)
	group.GET("/organizations/:organizationId/workshops/:workshopId/team", a.team)
	group.POST("/organizations/:organizationId/workshops/:workshopId/team/:memberId", limit, a.saveAssignment)
	group.POST("/organizations/:organizationId/workshops", limit, a.createWorkshop)
	group.GET("/organizations/:organizationId/workshops/:workshopId", a.invitationWorkshop)
	group.GET("/organizations/:organizationId/invitations", a.listInvitations)
	group.POST("/organizations/:organizationId/invitations", limit, a.sendInvitation)
	group.GET("/organizations/:organizationId/invitations/:invitationId", a.invitationDetails)
	group.POST("/organizations/:organizationId/invitations/:invitationId/accept", limit, a.acceptInvitation)
	group.POST("/organizations/:organizationId/invitations/:invitationId/revoke", limit, a.revokeInvitation)
}
func (a AuthRoutes) listWorkshops(c *gin.Context) {
	p, err := a.principal(c)
	if err != nil {
		fail(c, err)
		return
	}
	service := workshops.Service{Scope: a.Organizations.Scope}
	page, err := service.ListWorkshops(c.Request.Context(), p, c.Param("organizationId"), c.Query("after"), false)
	if errors.Is(err, d.ErrNotFound) {
		c.JSON(404, gin.H{"code": "not_found"})
		return
	}
	if err != nil {
		fail(c, err)
		return
	}
	items := make([]gin.H, 0, len(page.Items))
	for _, item := range page.Items {
		items = append(items, gin.H{"id": item.WorkshopID, "name": item.Name, "role": item.Role, "location": item.Location})
	}
	c.JSON(200, gin.H{"items": items, "nextCursor": page.Next})
}
func (a AuthRoutes) createWorkshop(c *gin.Context) {
	principal, err := a.principal(c)
	if err != nil {
		fail(c, err)
		return
	}
	var input struct{ Name, RequestID string }
	if !bind(c, &input) {
		return
	}
	request, err := uuid.Parse(input.RequestID)
	if err != nil || len(input.RequestID) != 36 {
		fail(c, d.ErrInvalid)
		return
	}
	organizationID := c.Param("organizationId")
	digest := sha256.Sum256([]byte("workshop:" + organizationID + ":" + principal.UserID + ":" + request.String()))
	id := hex.EncodeToString(digest[:16])
	service := workshops.Service{Scope: a.Organizations.Scope}
	if err := service.SaveWorkshop(c.Request.Context(), principal, id, organizationID, id, org.Profile{Name: strings.TrimSpace(input.Name)}, true); err != nil {
		fail(c, err)
		return
	}
	c.JSON(201, gin.H{"id": id})
}

func (a AuthRoutes) invitationWorkshop(c *gin.Context) {
	p, err := a.principal(c)
	if err != nil {
		fail(c, err)
		return
	}
	service := workshops.Service{Scope: a.Organizations.Scope}
	workshop, err := service.CheckWorkspace(c.Request.Context(), p, c.Param("organizationId"), c.Param("workshopId"), false)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"id": workshop.WorkshopID, "name": workshop.Name, "role": workshop.Role})
}

func (a AuthRoutes) listInvitations(c *gin.Context) {
	p, err := a.principal(c)
	if err != nil {
		fail(c, err)
		return
	}
	page, err := a.Auth.Accounts.ListInvitations(c.Request.Context(), p, c.Param("organizationId"), c.Query("after"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"items": page.Items, "nextCursor": page.Next})
}
func (a AuthRoutes) sendInvitation(c *gin.Context) {
	p, err := a.principal(c)
	if err != nil {
		fail(c, err)
		return
	}
	if a.InvitationMail == nil {
		fail(c, errors.New("invitation delivery unavailable"))
		return
	}
	var input struct {
		Email, RequestID string
		Role             d.Role
		Assignments      []struct {
			WorkshopID string
			Role       d.Role
		}
	}
	if !bind(c, &input) {
		return
	}
	request, err := uuid.Parse(input.RequestID)
	if err != nil {
		fail(c, d.ErrInvalid)
		return
	}
	org := c.Param("organizationId")
	sum := sha256.Sum256([]byte("invite:" + org + ":" + p.UserID + ":" + request.String()))
	id := hex.EncodeToString(sum[:16])
	assignments := make([]d.Assignment, 0, len(input.Assignments))
	for _, item := range input.Assignments {
		assignments = append(assignments, d.Assignment{WorkshopID: item.WorkshopID, Role: item.Role})
	}
	ctx := c.Request.Context()
	if err = a.Auth.Accounts.Invite(ctx, p, "invite:"+id, org, id, input.Email, input.Role, assignments); err != nil {
		fail(c, err)
		return
	}
	invite, err := a.Auth.Accounts.PendingDelivery(ctx, p, org, id)
	if err != nil {
		fail(c, err)
		return
	}
	err = a.InvitationMail.SendInvitation(ctx, invite.Email, a.Origin+invitationPath(org, id))
	if err != nil {
		c.JSON(502, gin.H{"code": "invitation_delivery_failed"})
		return
	}
	c.JSON(201, gin.H{"id": id, "expiresAt": invite.ExpiresAt})
}
func (a AuthRoutes) invitationDetails(c *gin.Context) {
	p, err := a.principal(c)
	if err != nil {
		fail(c, err)
		return
	}
	details, err := a.Auth.Accounts.InvitationDetails(c.Request.Context(), p, c.Param("organizationId"), c.Param("invitationId"))
	if errors.Is(err, d.ErrNotFound) {
		c.JSON(404, gin.H{"code": "invitation_unavailable"})
		return
	}
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, details)
}
func (a AuthRoutes) acceptInvitation(c *gin.Context) {
	p, err := a.principal(c)
	if err != nil {
		fail(c, err)
		return
	}
	org, id := c.Param("organizationId"), c.Param("invitationId")
	ctx := c.Request.Context()
	if err = a.Auth.Accounts.AcceptInvitation(ctx, p, "accept:"+org+":"+id, org, id); err != nil {
		fail(c, err)
		return
	}
	details, err := a.Auth.Accounts.InvitationDetails(ctx, p, org, id)
	if err != nil {
		fail(c, err)
		return
	}
	workspaces := workshops.Service{Scope: a.Organizations.Scope}
	page, err := workspaces.ListWorkshops(ctx, p, org, "", false)
	if err != nil {
		fail(c, err)
		return
	}
	workshopID := ""
	if len(page.Items) > 0 {
		workshopID = page.Items[0].WorkshopID
	}
	c.JSON(200, gin.H{"organizationId": details.OrganizationID, "workshopId": workshopID})
}
func (a AuthRoutes) revokeInvitation(c *gin.Context) {
	p, err := a.principal(c)
	if err != nil {
		fail(c, err)
		return
	}
	org, id := c.Param("organizationId"), c.Param("invitationId")
	if err = a.Auth.Accounts.RevokeInvitation(c.Request.Context(), p, "revoke:"+org+":"+id, org, id); err != nil {
		fail(c, err)
		return
	}
	c.Status(204)
}
