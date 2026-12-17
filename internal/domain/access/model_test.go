package access

import "testing"

func TestWorkspacePolicy(t *testing.T) {
	org := Organization{ID: "north", OwnerUserID: "owner"}
	parent := func(role Role, active bool, assigned Role, assignmentActive bool) []Membership {
		return []Membership{{OrganizationID: "north", Role: role, Active: active, Workshops: []Assignment{{WorkshopID: "garage", Role: assigned, Active: assignmentActive}}}}
	}
	for _, test := range []struct {
		name       string
		user       User
		workshop   Workshop
		historical bool
		want       Role
	}{
		{"implicit owner", User{ID: "owner"}, Workshop{ID: "garage", OrganizationID: "north"}, false, Owner},
		{"implicit admin", User{ID: "admin", Organizations: parent(Admin, true, Viewer, false)}, Workshop{ID: "garage", OrganizationID: "north"}, false, Admin},
		{"assigned mechanic", User{ID: "member", Organizations: parent(Member, true, Mechanic, true)}, Workshop{ID: "garage", OrganizationID: "north"}, false, Mechanic},
		{"revoked parent", User{ID: "member", Organizations: parent(Member, false, Mechanic, true)}, Workshop{ID: "garage", OrganizationID: "north"}, false, ""},
		{"revoked assignment", User{ID: "member", Organizations: parent(Member, true, Mechanic, false)}, Workshop{ID: "garage", OrganizationID: "north"}, false, ""},
		{"foreign workshop", User{ID: "owner"}, Workshop{ID: "garage", OrganizationID: "south"}, false, ""},
		{"archived manager", User{ID: "member", Organizations: parent(Member, true, Manager, true)}, Workshop{ID: "garage", OrganizationID: "north", Archived: true}, true, Manager},
		{"archived viewer", User{ID: "member", Organizations: parent(Member, true, Viewer, true)}, Workshop{ID: "garage", OrganizationID: "north", Archived: true}, true, ""},
		{"archived active route", User{ID: "owner"}, Workshop{ID: "garage", OrganizationID: "north", Archived: true}, false, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := WorkshopRole(test.user, org, test.workshop, test.historical); got != test.want {
				t.Fatalf("got %q, want %q", got, test.want)
			}
		})
	}
}
