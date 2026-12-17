package main

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strings"

	transport "github.com/JoseMa39/motrail-backend-core/cmd/api/controllers/http"
	"github.com/JoseMa39/motrail-backend-core/internal/infrastructure/google"
	"github.com/JoseMa39/motrail-backend-core/internal/infrastructure/mail"
	persistence "github.com/JoseMa39/motrail-backend-core/internal/infrastructure/persistence/mongodb"
	"github.com/JoseMa39/motrail-backend-core/internal/usecases/access"
	"github.com/JoseMa39/motrail-backend-core/internal/usecases/identity"
	"github.com/JoseMa39/motrail-backend-core/internal/usecases/organizations"
	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

func registerAuth(ctx context.Context, router *gin.Engine, db *mongo.Database) error {
	origin := strings.TrimSuffix(os.Getenv("MOTRAIL_APP_ORIGIN"), "/")
	if origin == "" {
		return nil
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil ||
		(u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1"))) {
		return errors.New("invalid MotRail app origin")
	}

	// The current deployment does not trust arbitrary proxy-forwarded client IPs.
	if err = router.SetTrustedProxies(nil); err != nil {
		return err
	}
	store := persistence.Store{DB: db}
	scope := access.Scope{Store: store}
	routes := transport.AuthRoutes{Auth: identity.Authentication{Accounts: identity.Service{Scope: scope}, Tokens: persistence.Tokens{Store: store}},
		Organizations: organizations.Service{Scope: scope}, Origin: origin}
	clientID, secret := os.Getenv("MOTRAIL_GOOGLE_CLIENT_ID"), os.Getenv("MOTRAIL_GOOGLE_CLIENT_SECRET")
	if clientID != "" || secret != "" {
		if clientID == "" || secret == "" {
			return errors.New("both Google OIDC credentials are required")
		}
		provider, err := google.New(ctx, clientID, secret, origin+"/v1/auth/google/callback")
		if err != nil {
			return errors.New("Google OIDC discovery failed")
		}
		routes.Google = provider
	}
	smtp := mail.Sender{Address: os.Getenv("MOTRAIL_SMTP_ADDRESS"), Username: os.Getenv("MOTRAIL_SMTP_USERNAME"), Password: os.Getenv("MOTRAIL_SMTP_PASSWORD"), From: os.Getenv("MOTRAIL_SMTP_FROM")}
	if smtp.Address != "" {
		if smtp.Username == "" || smtp.Password == "" || smtp.From == "" {
			return errors.New("SMTP credentials and sender are required")
		}
		routes.Mail = smtp
		routes.InvitationMail = smtp
	}
	routes.Register(router)
	return nil
}
