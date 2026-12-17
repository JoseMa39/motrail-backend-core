package workshops

import (
	organizations "github.com/JoseMa39/motrail-backend-core/internal/domain/organizations"
	"time"
)

type Workshop struct {
	ID, OrganizationID   string
	Profile              organizations.Profile
	Archived             bool
	CreatedAt, UpdatedAt time.Time
}

func EffectiveProfile(org organizations.Organization, workshop Workshop) organizations.Profile {
	profile := workshop.Profile
	defaults := org.Profile
	for _, pair := range []struct {
		field    *string
		fallback string
	}{
		{&profile.LegalName, defaults.LegalName}, {&profile.TaxID, defaults.TaxID}, {&profile.Email, defaults.Email},
		{&profile.Phone, defaults.Phone}, {&profile.Address, defaults.Address}, {&profile.Logo, defaults.Logo},
	} {
		if *pair.field == "" {
			*pair.field = pair.fallback
		}
	}
	return profile
}
