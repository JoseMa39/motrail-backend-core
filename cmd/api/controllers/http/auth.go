package http

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"
	"sync"
	"time"

	d "github.com/JoseMa39/motrail-backend-core/internal/domain/identity"
	org "github.com/JoseMa39/motrail-backend-core/internal/domain/organizations"
	"github.com/JoseMa39/motrail-backend-core/internal/usecases/identity"
	organizations "github.com/JoseMa39/motrail-backend-core/internal/usecases/organizations"
	"github.com/gin-gonic/gin"
)

type GoogleLogin interface {
	URL(string, string, string) string
	Exchange(context.Context, string, string, string) (d.Principal, error)
}
type RegistrationMail interface {
	SendRegistration(context.Context, string, string) error
}
type AuthRoutes struct {
	Auth           identity.Authentication
	Organizations  organizations.Service
	Google         GoogleLogin
	Mail           RegistrationMail
	InvitationMail InvitationMail
	Origin         string
}

const sessionCookie = "motrail_session"
const oauthCookie = "motrail_oauth"

func (a AuthRoutes) Register(engine *gin.Engine) {
	group := engine.Group("/v1")
	group.Use(func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.Header("Referrer-Policy", "no-referrer")
		if c.Request.Method == http.MethodPost && c.GetHeader("Origin") != a.Origin {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"code": "invalid_origin"})
		}
	})
	limit := authLimit()
	group.GET("/auth/google", limit, a.startGoogle)
	group.GET("/auth/google/callback", a.finishGoogle)
	group.POST("/auth/register", limit, a.requestRegistration)
	group.POST("/auth/register/complete", limit, a.completeRegistration)
	group.POST("/auth/login", limit, a.login)
	group.POST("/auth/logout", a.logout)
	group.GET("/auth/session", a.session)
	group.POST("/organizations", limit, a.createOrganization)
	a.inviteRoutes(group, limit)
	a.detailRoutes(group, limit)
}
func authLimit() gin.HandlerFunc {
	var mutex sync.Mutex
	counts := map[string]int{}
	var window time.Time
	return func(c *gin.Context) {
		mutex.Lock()
		now := time.Now()
		if now.Sub(window) >= time.Minute {
			window = now
			clear(counts)
		}
		key := c.ClientIP()
		count, seen := counts[key]
		allowed := count < 20 && (seen || len(counts) < 4096)
		if allowed {
			counts[key] = count + 1
		}
		mutex.Unlock()
		if !allowed {
			c.AbortWithStatusJSON(429, gin.H{"code": "try_later"})
		}
	}
}

func (a AuthRoutes) cookie(c *gin.Context, name, value, path string, age int) {
	http.SetCookie(c.Writer, &http.Cookie{Name: name, Value: value, Path: path, MaxAge: age, HttpOnly: true, Secure: strings.HasPrefix(a.Origin, "https://"), SameSite: http.SameSiteLaxMode})
}
func fail(c *gin.Context, err error) {
	switch {
	case errors.Is(err, d.ErrInvalid):
		c.JSON(400, gin.H{"code": "invalid_input"})
	case errors.Is(err, d.ErrUnauthenticated):
		c.JSON(401, gin.H{"code": "unauthenticated"})
	case errors.Is(err, d.ErrNotFound):
		c.JSON(400, gin.H{"code": "invalid_link"})
	case errors.Is(err, d.ErrConflict):
		c.JSON(409, gin.H{"code": "account_conflict"})
	case errors.Is(err, d.ErrDenied):
		c.JSON(403, gin.H{"code": "access_denied"})
	default:
		c.JSON(503, gin.H{"code": "unavailable"})
	}
}
func bind(c *gin.Context, value any) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	if err := c.ShouldBindJSON(value); err != nil {
		fail(c, d.ErrInvalid)
		return false
	}
	return true
}
func (a AuthRoutes) setSession(c *gin.Context, p d.Principal) error {
	token, err := a.Auth.StartSession(c.Request.Context(), p)
	if err != nil {
		return err
	}
	a.cookie(c, sessionCookie, token, "/", int(identity.SessionDuration.Seconds()))
	return nil
}
func (a AuthRoutes) principal(c *gin.Context) (d.Principal, error) {
	token, _ := c.Cookie(sessionCookie)
	return a.Auth.Principal(c.Request.Context(), token)
}
func (a AuthRoutes) startGoogle(c *gin.Context) {
	if a.Google == nil {
		fail(c, errors.New("Google login unavailable"))
		return
	}
	ticket := identity.Ticket{Kind: "google", ReturnTo: invitationContinuation(c.Query("returnTo")), Nonce: identity.RandomToken(), Verifier: identity.RandomToken(), ExpiresAt: time.Now().Add(5 * time.Minute)}
	state, err := a.Auth.IssueTicket(c.Request.Context(), ticket)
	if err != nil {
		fail(c, err)
		return
	}
	a.cookie(c, oauthCookie, state, "/v1/auth/google", 300)
	c.Redirect(http.StatusSeeOther, a.Google.URL(state, ticket.Nonce, ticket.Verifier))
}
func (a AuthRoutes) finishGoogle(c *gin.Context) {
	returnTo := ""
	failure := func() { c.Redirect(http.StatusSeeOther, a.Origin+withContinuation("/login?error=google", returnTo)) }
	state, err := c.Cookie(oauthCookie)
	if a.Google == nil || err != nil || state != c.Query("state") || c.Query("code") == "" {
		failure()
		return
	}
	a.cookie(c, oauthCookie, "", "/v1/auth/google", -1)
	ctx := c.Request.Context()
	ticket, err := a.Auth.TakeTicket(ctx, state, "google")
	if err != nil {
		failure()
		return
	}
	returnTo = invitationContinuation(ticket.ReturnTo)
	principal, err := a.Google.Exchange(ctx, c.Query("code"), ticket.Nonce, ticket.Verifier)
	if err != nil {
		failure()
		return
	}
	if err = a.Auth.Accounts.RegisterAccount(ctx, principal); err != nil {
		if errors.Is(err, d.ErrConflict) {
			c.Redirect(http.StatusSeeOther, a.Origin+withContinuation("/login?error=account", returnTo))
			return
		}
		failure()
		return
	}
	if err = a.setSession(c, principal); err != nil {
		failure()
		return
	}
	destination := returnTo
	if destination == "" {
		destination = "/onboarding"
	}
	c.Redirect(http.StatusSeeOther, a.Origin+destination)
}
func (a AuthRoutes) requestRegistration(c *gin.Context) {
	if a.Mail == nil {
		fail(c, errors.New("registration unavailable"))
		return
	}
	var input struct{ Email, ReturnTo string }
	if !bind(c, &input) {
		return
	}
	email, err := d.NormalizeEmail(input.Email)
	if err != nil {
		fail(c, err)
		return
	}
	ctx := c.Request.Context()
	token, err := a.Auth.IssueTicket(ctx, identity.Ticket{Kind: "register", Email: email, ExpiresAt: time.Now().Add(30 * time.Minute)})
	if err == nil {
		err = a.Mail.SendRegistration(ctx, email, a.Origin+withContinuation("/register/complete", invitationContinuation(input.ReturnTo))+"#token="+url.QueryEscape(token))
	}
	if err != nil {
		fail(c, err)
		return
	}
	c.Status(202)
}
func (a AuthRoutes) completeRegistration(c *gin.Context) {
	var input struct{ Token, Password string }
	if !bind(c, &input) {
		return
	}
	p, err := a.Auth.RegisterEmail(c.Request.Context(), input.Token, input.Password)
	if err == nil {
		err = a.setSession(c, p)
	}
	if err != nil {
		fail(c, err)
		return
	}
	c.Status(204)
}
func (a AuthRoutes) login(c *gin.Context) {
	var input struct{ Email, Password string }
	if !bind(c, &input) {
		return
	}
	p, err := a.Auth.LoginEmail(c.Request.Context(), input.Email, input.Password)
	if err == nil {
		err = a.setSession(c, p)
	}
	if err != nil {
		fail(c, err)
		return
	}
	c.Status(204)
}
func (a AuthRoutes) logout(c *gin.Context) {
	token, _ := c.Cookie(sessionCookie)
	if err := a.Auth.EndSession(c.Request.Context(), token); err != nil {
		fail(c, err)
		return
	}
	a.cookie(c, sessionCookie, "", "/", -1)
	c.Status(204)
}
func (a AuthRoutes) session(c *gin.Context) {
	p, err := a.principal(c)
	if err != nil {
		fail(c, err)
		return
	}
	page, err := a.Organizations.ListOrganizations(c.Request.Context(), p, c.Query("after"))
	if err != nil {
		fail(c, err)
		return
	}
	items := make([]gin.H, 0, len(page.Items))
	for _, item := range page.Items {
		items = append(items, gin.H{"id": item.OrganizationID, "name": item.Name, "role": item.Role, "location": item.Location})
	}
	profile, err := a.Auth.Accounts.PersonalProfile(c.Request.Context(), p)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"email": p.VerifiedEmail, "name": profile.Name, "organizations": items, "nextCursor": page.Next})
}
func (a AuthRoutes) createOrganization(c *gin.Context) {
	p, err := a.principal(c)
	if err != nil {
		fail(c, err)
		return
	}
	var input struct{ Name, RequestID string }
	if !bind(c, &input) {
		return
	}
	requestID, err := uuid.Parse(input.RequestID)
	if err != nil || len(input.RequestID) != 36 {
		fail(c, d.ErrInvalid)
		return
	}
	digest := sha256.Sum256([]byte(p.UserID + ":" + requestID.String()))
	id := hex.EncodeToString(digest[:16])
	err = a.Organizations.CreateOrganization(c.Request.Context(), p, id, id, org.Profile{Name: strings.TrimSpace(input.Name)})
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(201, gin.H{"id": id})
}
