package access

import (
	"strings"

	identity "github.com/JoseMa39/motrail-backend-core/internal/domain/identity"
	org "github.com/JoseMa39/motrail-backend-core/internal/domain/organizations"
)

type EntityProfile struct {
	Name         *string `json:"name,omitempty"`
	Email        *string `json:"email,omitempty"`
	Phone        *string `json:"phone,omitempty"`
	Address      *string `json:"address,omitempty"`
	Complement   *string `json:"complement,omitempty"`
	PostalCode   *string `json:"postalCode,omitempty"`
	Municipality *string `json:"municipality,omitempty"`
	Province     *string `json:"province,omitempty"`
	Country      *string `json:"country,omitempty"`
}

func (patch EntityProfile) Apply(profile *org.Profile) error {
	for _, field := range []struct {
		input  *string
		target *string
		limit  int
	}{
		{patch.Name, &profile.Name, 100}, {patch.Email, &profile.Email, 254},
		{patch.Phone, &profile.Phone, 50}, {patch.Address, &profile.Address, 250},
		{patch.Complement, &profile.Complement, 150}, {patch.PostalCode, &profile.PostalCode, 20},
		{patch.Municipality, &profile.Municipality, 100}, {patch.Province, &profile.Province, 100},
		{patch.Country, &profile.Country, 100},
	} {
		if field.input == nil {
			continue
		}
		value := strings.TrimSpace(*field.input)
		if len(value) > field.limit {
			return identity.ErrInvalid
		}
		*field.target = value
	}
	if !ValidProfile(*profile) {
		return identity.ErrInvalid
	}
	if patch.Email != nil && profile.Email != "" {
		if _, err := identity.NormalizeEmail(profile.Email); err != nil {
			return err
		}
	}
	return nil
}

func ProfileDetails(profile org.Profile) EntityProfile {
	return EntityProfile{
		Name: &profile.Name, Email: &profile.Email, Phone: &profile.Phone, Address: &profile.Address,
		Complement: &profile.Complement, PostalCode: &profile.PostalCode, Municipality: &profile.Municipality,
		Province: &profile.Province, Country: &profile.Country,
	}
}

func Location(profile org.Profile) string {
	parts := []string{}
	for _, value := range []string{profile.Municipality, profile.Province, profile.Country} {
		if value != "" {
			parts = append(parts, value)
		}
	}
	return strings.Join(parts, ", ")
}
