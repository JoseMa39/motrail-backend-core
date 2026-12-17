package http

import (
	"crypto/sha256"
	"encoding/hex"

	d "github.com/JoseMa39/motrail-backend-core/internal/domain/identity"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func (a AuthRoutes) team(c *gin.Context) {
	principal, err := a.principal(c)
	if err != nil {
		fail(c, err)
		return
	}
	page, err := a.Auth.Accounts.Team(c.Request.Context(), principal, c.Param("organizationId"), c.Param("workshopId"), c.Query("after"))
	if err != nil {
		fail(c, err)
		return
	}
	items := make([]gin.H, 0, len(page.Items))
	for _, member := range page.Items {
		items = append(items, gin.H{"id": member.ID, "name": member.Name, "organizationRole": member.OrganizationRole, "role": member.Role, "active": member.Active})
	}
	c.JSON(200, gin.H{"items": items, "nextCursor": page.Next})
}

func (a AuthRoutes) saveAssignment(c *gin.Context) {
	principal, err := a.principal(c)
	if err != nil {
		fail(c, err)
		return
	}
	var input struct {
		RequestID string
		Role      d.Role
		Active    *bool
	}
	if !bind(c, &input) {
		return
	}
	request, err := uuid.Parse(input.RequestID)
	if err != nil || len(input.RequestID) != 36 || input.Active == nil || !d.ValidWorkshopRole(input.Role) {
		fail(c, d.ErrInvalid)
		return
	}
	org, workshop, member := c.Param("organizationId"), c.Param("workshopId"), c.Param("memberId")
	digest := sha256.Sum256([]byte("assignment:" + principal.UserID + ":" + request.String()))
	err = a.Auth.Accounts.Assign(c.Request.Context(), principal, hex.EncodeToString(digest[:16]), org, workshop, member, input.Role, *input.Active)
	if err != nil {
		fail(c, err)
		return
	}
	c.Status(204)
}
