package google

import (
	"context"
	"errors"
	"strings"

	d "github.com/JoseMa39/motrail-backend-core/internal/domain/identity"
	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

type Login struct {
	oauth  oauth2.Config
	verify *oidc.IDTokenVerifier
}

func New(ctx context.Context, id, secret, callback string) (Login, error) {
	provider, err := oidc.NewProvider(ctx, "https://accounts.google.com")
	if err != nil {
		return Login{}, err
	}
	return Login{
		oauth:  oauth2.Config{ClientID: id, ClientSecret: secret, RedirectURL: callback, Endpoint: provider.Endpoint(), Scopes: []string{oidc.ScopeOpenID, "email"}},
		verify: provider.Verifier(&oidc.Config{ClientID: id}),
	}, nil
}
func (g Login) URL(state, nonce, verifier string) string {
	return g.oauth.AuthCodeURL(state, oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier))
}
func (g Login) Exchange(ctx context.Context, code, nonce, verifier string) (d.Principal, error) {
	tokens, err := g.oauth.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return d.Principal{}, err
	}
	raw, _ := tokens.Extra("id_token").(string)
	token, err := g.verify.Verify(ctx, raw)
	if err != nil || token.Nonce != nonce || token.Subject == "" {
		return d.Principal{}, errors.New("invalid Google identity")
	}
	var claims struct {
		Email    string
		Verified bool `json:"email_verified"`
	}
	if err = token.Claims(&claims); err != nil || !claims.Verified {
		return d.Principal{}, errors.New("unverified Google email")
	}
	// For unmanaged third-party addresses, Google does not establish current mailbox ownership.
	if !gAuthoritative(token, claims.Email) {
		return d.Principal{}, errors.New("Google is not authoritative for this email")
	}
	return d.Principal{UserID: "google:" + token.Subject, VerifiedEmail: claims.Email}, nil
}

func gAuthoritative(token *oidc.IDToken, email string) bool {
	if strings.HasSuffix(strings.ToLower(email), "@gmail.com") {
		return true
	}
	var claims struct {
		HostedDomain string `json:"hd"`
	}
	return token.Claims(&claims) == nil && claims.HostedDomain != ""
}
