package organizations

import (
	"time"
)

type Profile struct{ Name, LegalName, TaxID, Email, Phone, Address, Logo string }
type Organization struct {
	ID, OwnerUserID      string
	Profile              Profile
	Version              int64
	CreatedAt, UpdatedAt time.Time
}
