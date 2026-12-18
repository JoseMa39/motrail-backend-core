package http

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	stdhttp "net/http"

	d "github.com/JoseMa39/motrail-backend-core/internal/domain/identity"
	"github.com/JoseMa39/motrail-backend-core/internal/usecases/access"
	"github.com/JoseMa39/motrail-backend-core/internal/usecases/identity"
	"github.com/JoseMa39/motrail-backend-core/internal/usecases/workshops"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func (a AuthRoutes) detailRoutes(group *gin.RouterGroup, limit gin.HandlerFunc) {
	group.GET("/account/profile", a.personalProfile)
	group.POST("/account/profile", limit, a.savePersonalProfile)
	group.POST("/account/password", limit, a.changePassword)
	group.GET("/organizations/:organizationId/details", a.entityDetails)
	group.POST("/organizations/:organizationId/details", limit, a.saveEntityDetails)
	group.GET("/organizations/:organizationId/workshops/:workshopId/details", a.entityDetails)
	group.POST("/organizations/:organizationId/workshops/:workshopId/details", limit, a.saveEntityDetails)
}

func bindDetails(c *gin.Context, input any) bool {
	decoder := json.NewDecoder(stdhttp.MaxBytesReader(c.Writer, c.Request.Body, 4096))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(input); err != nil || decoder.Decode(new(any)) != io.EOF {
		fail(c, d.ErrInvalid)
		return false
	}
	return true
}

func (a AuthRoutes) personalProfile(c *gin.Context) {
	p, err := a.principal(c)
	if err != nil {
		fail(c, err)
		return
	}
	profile, err := a.Auth.Accounts.PersonalProfile(c.Request.Context(), p)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, profile)
}

func (a AuthRoutes) savePersonalProfile(c *gin.Context) {
	p, err := a.principal(c)
	if err != nil {
		fail(c, err)
		return
	}
	var input identity.ProfilePatch
	if !bindDetails(c, &input) {
		return
	}
	if err := a.Auth.Accounts.UpdatePersonalProfile(c.Request.Context(), p, input); err != nil {
		fail(c, err)
		return
	}
	c.Status(204)
}

func (a AuthRoutes) changePassword(c *gin.Context) {
	p, err := a.principal(c)
	if err != nil {
		fail(c, err)
		return
	}
	var input struct{ CurrentPassword, NewPassword string }
	if !bindDetails(c, &input) {
		return
	}
	token, err := a.Auth.ChangePassword(c.Request.Context(), p, input.CurrentPassword, input.NewPassword)
	if err != nil {
		fail(c, err)
		return
	}
	a.cookie(c, sessionCookie, token, "/", int(identity.SessionDuration.Seconds()))
	c.Status(204)
}

func (a AuthRoutes) entityDetails(c *gin.Context) {
	p, err := a.principal(c)
	if err != nil {
		fail(c, err)
		return
	}
	org, workshop := c.Param("organizationId"), c.Param("workshopId")
	if workshop == "" {
		profile, role, err := a.Organizations.Details(c.Request.Context(), p, org)
		if err != nil {
			fail(c, err)
			return
		}
		c.JSON(200, gin.H{"profile": access.ProfileDetails(profile), "role": role, "canEdit": access.Administrator(role)})
		return
	}
	service := workshops.Service{Scope: a.Organizations.Scope}
	profile, role, err := service.Details(c.Request.Context(), p, org, workshop)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"profile": access.ProfileDetails(profile), "role": role, "canEdit": access.Administrator(role) || role == d.Manager})
}

func (a AuthRoutes) saveEntityDetails(c *gin.Context) {
	p, err := a.principal(c)
	if err != nil {
		fail(c, err)
		return
	}
	var input struct {
		RequestID string               `json:"requestId"`
		Profile   access.EntityProfile `json:"profile"`
	}
	if !bindDetails(c, &input) {
		return
	}
	request, err := uuid.Parse(input.RequestID)
	if err != nil || len(input.RequestID) != 36 {
		fail(c, d.ErrInvalid)
		return
	}
	org, workshop := c.Param("organizationId"), c.Param("workshopId")
	hash := sha256.Sum256([]byte("details:" + p.UserID + ":" + request.String()))
	id := hex.EncodeToString(hash[:16])
	if workshop == "" {
		err = a.Organizations.UpdateDetails(c.Request.Context(), p, id, org, input.Profile)
	} else {
		service := workshops.Service{Scope: a.Organizations.Scope}
		err = service.UpdateDetails(c.Request.Context(), p, id, org, workshop, input.Profile)
	}
	if err != nil {
		fail(c, err)
		return
	}
	c.Status(204)
}
