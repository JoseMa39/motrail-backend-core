package identity

import (
	"context"
	"errors"

	domain "github.com/JoseMa39/motrail-backend-core/internal/domain/identity"
	"github.com/JoseMa39/motrail-backend-core/internal/usecases/access"
)

// RegisterAccount binds a verified provider subject to its MotRail account.
func (s Service) RegisterAccount(ctx context.Context, principal domain.Principal) error {
	email, err := domain.NormalizeEmail(principal.VerifiedEmail)
	if principal.UserID == "" || err != nil {
		return domain.ErrUnauthenticated
	}
	return s.Store.Write(ctx, func(tx access.Transaction) error {
		user, err := tx.User(principal.UserID)
		if errors.Is(err, domain.ErrNotFound) {
			return tx.SaveUser(domain.User{ID: principal.UserID, Email: email, Verified: true})
		}
		if err != nil {
			return err
		}
		if user.Email != email {
			return domain.ErrConflict
		}
		if user.Verified {
			return nil
		}
		user.Verified = true
		return tx.SaveUser(user)
	})
}
