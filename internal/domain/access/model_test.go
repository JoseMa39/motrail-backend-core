package access

import (
	identity "github.com/JoseMa39/motrail-backend-core/internal/domain/identity"
	organizations "github.com/JoseMa39/motrail-backend-core/internal/domain/organizations"
	workshops "github.com/JoseMa39/motrail-backend-core/internal/domain/workshops"
	"testing"
)

func TestWorkspacePolicy(t *testing.T) {
	org := organizations.Organization{ID: "north", OwnerUserID: "owner"}
	parent := func(role identity.Role, active bool, assigned identity.Role, assignmentActive bool) []identity.Membership {
		return []identity.Membership{{OrganizationID: "north", Role: role, Active: active, Workshops: []identity.Assignment{{WorkshopID: "garage", Role: assigned, Active: assignmentActive}}}}
	}
	for _, test := range []struct {
		name       string
		user       identity.User
		workshop   workshops.Workshop
		historical bool
		want       identity.Role
	}{
		{"owner membership", identity.User{ID: "owner", Organizations: parent(identity.Owner, true, "", false)}, workshops.Workshop{ID: "garage", OrganizationID: "north"}, false, identity.Owner},
		{"owner metadata alone grants no access", identity.User{ID: "owner"}, workshops.Workshop{ID: "garage", OrganizationID: "north"}, false, ""},
		{"implicit admin", identity.User{ID: "admin", Organizations: parent(identity.Admin, true, identity.Viewer, false)}, workshops.Workshop{ID: "garage", OrganizationID: "north"}, false, identity.Admin},
		{"assigned mechanic", identity.User{ID: "member", Organizations: parent(identity.Member, true, identity.Mechanic, true)}, workshops.Workshop{ID: "garage", OrganizationID: "north"}, false, identity.Mechanic},
		{"revoked parent", identity.User{ID: "member", Organizations: parent(identity.Member, false, identity.Mechanic, true)}, workshops.Workshop{ID: "garage", OrganizationID: "north"}, false, ""},
		{"revoked assignment", identity.User{ID: "member", Organizations: parent(identity.Member, true, identity.Mechanic, false)}, workshops.Workshop{ID: "garage", OrganizationID: "north"}, false, ""},
		{"foreign workshop", identity.User{ID: "owner"}, workshops.Workshop{ID: "garage", OrganizationID: "south"}, false, ""},
		{"archived manager", identity.User{ID: "member", Organizations: parent(identity.Member, true, identity.Manager, true)}, workshops.Workshop{ID: "garage", OrganizationID: "north", Archived: true}, true, identity.Manager},
		{"archived viewer", identity.User{ID: "member", Organizations: parent(identity.Member, true, identity.Viewer, true)}, workshops.Workshop{ID: "garage", OrganizationID: "north", Archived: true}, true, ""},
		{"archived active route", identity.User{ID: "owner", Organizations: parent(identity.Owner, true, "", false)}, workshops.Workshop{ID: "garage", OrganizationID: "north", Archived: true}, false, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := WorkshopRole(test.user, org, test.workshop, test.historical); got != test.want {
				t.Fatalf("got %q, want %q", got, test.want)
			}
		})
	}
}
