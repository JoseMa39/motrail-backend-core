package identity

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"time"
	"unicode/utf8"

	d "github.com/JoseMa39/motrail-backend-core/internal/domain/identity"
	"github.com/JoseMa39/motrail-backend-core/internal/usecases/access"
	"golang.org/x/crypto/argon2"
)

type Authentication struct {
	Accounts Service
	Tokens   TokenStore
}

type Ticket struct {
	Kind, Email, Nonce, Verifier, ReturnTo string
	ExpiresAt                              time.Time
}
type Session struct {
	UserID            string
	CredentialVersion int64
	ExpiresAt         time.Time
}
type TokenStore interface {
	PutTicket(context.Context, string, Ticket) error
	TakeTicket(context.Context, string, string, time.Time) (Ticket, error)
	PutSession(context.Context, string, Session) error
	Session(context.Context, string, time.Time) (Session, error)
	DeleteSession(context.Context, string) error
}

const SessionDuration = 12 * time.Hour

func RandomToken() string {
	var secret [32]byte
	rand.Read(secret[:])
	return base64.RawURLEncoding.EncodeToString(secret[:])
}

func digest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func (a Authentication) IssueTicket(ctx context.Context, t Ticket) (string, error) {
	token := RandomToken()
	return token, a.Tokens.PutTicket(ctx, digest(token), t)
}
func (a Authentication) TakeTicket(ctx context.Context, token, kind string) (Ticket, error) {
	if len(token) != 43 {
		return Ticket{}, d.ErrInvalid
	}
	return a.Tokens.TakeTicket(ctx, digest(token), kind, a.Accounts.Now())
}

func passwordHash(password string, salt []byte) []byte {
	return argon2.IDKey([]byte(password), salt, 2, 19*1024, 1, 32)
}
func verifyPassword(stored, password string) bool {
	decoded, err := base64.RawStdEncoding.DecodeString(stored)
	valid := err == nil && len(decoded) == 48
	if !valid {
		decoded = make([]byte, 48)
	}
	candidate := passwordHash(password, decoded[:16])
	return subtle.ConstantTimeCompare(candidate, decoded[16:]) == 1 && valid
}

func (a Authentication) RegisterEmail(ctx context.Context, token, password string) (d.Principal, error) {
	if utf8.RuneCountInString(password) < 15 || len(password) > 256 {
		return d.Principal{}, d.ErrInvalid
	}
	ticket, err := a.TakeTicket(ctx, token, "register")
	if err != nil {
		return d.Principal{}, err
	}
	salt := make([]byte, 16)
	rand.Read(salt)
	stored := base64.RawStdEncoding.EncodeToString(append(salt, passwordHash(password, salt)...))
	user := d.User{ID: "email:" + RandomToken(), Email: ticket.Email, Verified: true, PasswordHash: stored}
	err = a.Accounts.Store.Write(ctx, func(tx access.Transaction) error { return tx.SaveUser(user) })
	if err != nil {
		return d.Principal{}, err
	}
	return d.Principal{UserID: user.ID, VerifiedEmail: user.Email, CredentialVersion: user.CredentialVersion}, nil
}

func (a Authentication) LoginEmail(ctx context.Context, input, password string) (d.Principal, error) {
	email, err := d.NormalizeEmail(input)
	if err != nil || len(password) > 256 {
		return d.Principal{}, d.ErrUnauthenticated
	}
	var user d.User
	err = a.Accounts.Store.Read(ctx, func(r access.Reader) error {
		var readErr error
		user, readErr = r.UserByEmail(email)
		return readErr
	})
	if err != nil && !errors.Is(err, d.ErrNotFound) {
		return d.Principal{}, err
	}
	if !verifyPassword(user.PasswordHash, password) || !user.Verified {
		return d.Principal{}, d.ErrUnauthenticated
	}
	return d.Principal{UserID: user.ID, VerifiedEmail: user.Email, CredentialVersion: user.CredentialVersion}, nil
}

func (a Authentication) StartSession(ctx context.Context, p d.Principal) (string, error) {
	token := RandomToken()
	return token, a.Tokens.PutSession(ctx, digest(token), Session{UserID: p.UserID, CredentialVersion: p.CredentialVersion, ExpiresAt: a.Accounts.Now().Add(SessionDuration)})
}
func (a Authentication) Principal(ctx context.Context, token string) (p d.Principal, err error) {
	if len(token) != 43 {
		return p, d.ErrUnauthenticated
	}
	session, err := a.Tokens.Session(ctx, digest(token), a.Accounts.Now())
	if errors.Is(err, d.ErrNotFound) {
		return p, d.ErrUnauthenticated
	}
	if err != nil {
		return p, err
	}
	err = a.Accounts.Store.Read(ctx, func(r access.Reader) error {
		user, err := access.Actor(r, d.Principal{UserID: session.UserID, CredentialVersion: session.CredentialVersion})
		if err != nil {
			return err
		}
		if !user.Verified || user.CredentialVersion != session.CredentialVersion {
			return d.ErrUnauthenticated
		}
		p = d.Principal{UserID: user.ID, VerifiedEmail: user.Email, CredentialVersion: user.CredentialVersion}
		return nil
	})
	return
}
func (a Authentication) EndSession(ctx context.Context, token string) error {
	if len(token) != 43 {
		return nil
	}
	return a.Tokens.DeleteSession(ctx, digest(token))
}
