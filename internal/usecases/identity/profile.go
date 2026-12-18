package identity

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"strings"
	"time"
	"unicode/utf8"

	d "github.com/JoseMa39/motrail-backend-core/internal/domain/identity"
	"github.com/JoseMa39/motrail-backend-core/internal/usecases/access"
)

type PersonalProfile struct {
	Name         string `json:"name"`
	Email        string `json:"email"`
	Phone        string `json:"phone"`
	BirthDate    string `json:"birthDate"`
	SignInMethod string `json:"signInMethod"`
}

type ProfilePatch struct {
	Name      *string `json:"name"`
	Phone     *string `json:"phone"`
	BirthDate *string `json:"birthDate"`
}

func (s Service) PersonalProfile(ctx context.Context, principal d.Principal) (profile PersonalProfile, err error) {
	err = s.Store.Read(ctx, func(r access.Reader) error {
		user, err := access.Actor(r, principal)
		if err != nil {
			return err
		}
		method := "google"
		if user.PasswordHash != "" {
			method = "password"
		}
		profile = PersonalProfile{user.Name, user.Email, user.Phone, user.BirthDate, method}
		return nil
	})
	return
}

func (s Service) UpdatePersonalProfile(ctx context.Context, principal d.Principal, patch ProfilePatch) error {
	if patch.Name == nil && patch.Phone == nil && patch.BirthDate == nil {
		return d.ErrInvalid
	}
	return s.Store.Write(ctx, func(tx access.Transaction) error {
		user, err := access.Actor(tx, principal)
		if err != nil {
			return err
		}
		if patch.Name != nil {
			user.Name = strings.TrimSpace(*patch.Name)
			if user.Name == "" || len(user.Name) > 100 {
				return d.ErrInvalid
			}
		}
		if patch.Phone != nil {
			user.Phone = strings.TrimSpace(*patch.Phone)
			if len(user.Phone) > 50 {
				return d.ErrInvalid
			}
		}
		if patch.BirthDate != nil {
			user.BirthDate = *patch.BirthDate
			if user.BirthDate != "" {
				date, err := time.Parse(time.DateOnly, user.BirthDate)
				if err != nil || date.Year() < 1 || date.Format(time.DateOnly) != user.BirthDate || date.After(s.Now()) {
					return d.ErrInvalid
				}
			}
		}
		return tx.SaveUser(user)
	})
}

func (a Authentication) ChangePassword(ctx context.Context, principal d.Principal, current, next string) (string, error) {
	if len(current) > 256 || len(next) > 256 || utf8.RuneCountInString(next) < 15 || next == current {
		return "", d.ErrInvalid
	}
	var user d.User
	err := a.Accounts.Store.Read(ctx, func(r access.Reader) error {
		var err error
		user, err = access.Actor(r, principal)
		return err
	})
	if err != nil {
		return "", err
	}
	if user.PasswordHash == "" {
		return "", d.ErrDenied
	}
	if !verifyPassword(user.PasswordHash, current) {
		return "", d.ErrDenied
	}
	salt := make([]byte, 16)
	rand.Read(salt)
	nextHash := base64.RawStdEncoding.EncodeToString(append(salt, passwordHash(next, salt)...))
	rotated := principal
	rotated.CredentialVersion++
	// Prepare the replacement before changing the version. Its token is only sent after commit.
	token, err := a.StartSession(ctx, rotated)
	if err != nil {
		return "", err
	}
	err = a.Accounts.Store.Write(ctx, func(tx access.Transaction) error {
		account, err := access.Actor(tx, principal)
		if err != nil {
			return err
		}
		if account.PasswordHash != user.PasswordHash {
			return d.ErrConflict
		}
		account.PasswordHash, account.CredentialVersion = nextHash, rotated.CredentialVersion
		return tx.SaveUser(account)
	})
	if err != nil {
		_ = a.EndSession(ctx, token)
		return "", err
	}
	return token, nil
}
