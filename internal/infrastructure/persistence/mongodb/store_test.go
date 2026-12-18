package mongodb

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/JoseMa39/motrail-backend-core/internal/domain/access"
	d "github.com/JoseMa39/motrail-backend-core/internal/domain/identity"
	"github.com/JoseMa39/motrail-backend-core/internal/domain/organizations"
	app "github.com/JoseMa39/motrail-backend-core/internal/usecases/access"
	identityUseCase "github.com/JoseMa39/motrail-backend-core/internal/usecases/identity"
	orgUseCase "github.com/JoseMa39/motrail-backend-core/internal/usecases/organizations"
	workshopUseCase "github.com/JoseMa39/motrail-backend-core/internal/usecases/workshops"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func require(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func wantError(t *testing.T, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestReplicaSetAccess(t *testing.T) {
	uri := os.Getenv("MOTRAIL_TEST_MONGODB_URI")
	if uri == "" {
		t.Skip("set MOTRAIL_TEST_MONGODB_URI for replica-set integration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	require(t, err)
	defer client.Disconnect(ctx)
	db := client.Database(fmt.Sprintf("motrail_b00_test_%d", time.Now().UnixNano()))
	defer db.Drop(ctx)
	require(t, ApplySchema(ctx, db))
	require(t, ApplySchema(ctx, db))
	require(t, CheckSchema(ctx, db))

	store := Store{DB: db}
	clock := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	scope := app.Scope{Store: store, Clock: func() time.Time { return clock }}
	orgService := orgUseCase.Service{Scope: scope}
	workshopService := workshopUseCase.Service{Scope: scope}
	identityService := identityUseCase.Service{Scope: scope}
	profile := organizations.Profile{Name: "Synthetic workshop"}
	owner := d.Principal{UserID: "owner", VerifiedEmail: "owner@example.test"}
	manager := d.Principal{UserID: "manager", VerifiedEmail: "manager@example.test"}
	viewer := d.Principal{UserID: "viewer", VerifiedEmail: "viewer@example.test"}
	for _, identity := range []d.User{
		{ID: owner.UserID, Email: "owner@example.test", Verified: true},
		{ID: manager.UserID, Email: "manager@example.test", Verified: true, Organizations: []d.Membership{
			{OrganizationID: "north", Role: d.Member, Active: true, Workshops: []d.Assignment{{WorkshopID: "north-1", Role: d.Manager, Active: true}}},
			{OrganizationID: "south", Role: d.Admin, Active: true},
		}},
		{ID: "unverified", Email: "unverified@example.test"},
	} {
		require(t, store.Write(ctx, func(tx app.Transaction) error { return tx.SaveUser(identity) }))
	}

	selfService := d.Principal{UserID: "new-subject", VerifiedEmail: "NEW@EXAMPLE.TEST"}
	wantError(t, identityService.RegisterAccount(ctx, d.Principal{UserID: "unverified"}), d.ErrUnauthenticated)
	require(t, identityService.RegisterAccount(ctx, selfService))
	require(t, identityService.RegisterAccount(ctx, selfService))
	wantError(t, identityService.RegisterAccount(ctx, d.Principal{UserID: "another-subject", VerifiedEmail: selfService.VerifiedEmail}), d.ErrConflict)
	wantError(t, orgService.CreateOrganization(ctx, d.Principal{UserID: selfService.UserID, VerifiedEmail: "wrong@example.test"}, "wrong-email", "wrong-org", profile), d.ErrDenied)
	require(t, orgService.CreateOrganization(ctx, selfService, "create-self-service", "self-service", profile))
	created, err := orgService.ListOrganizations(ctx, selfService, "")
	require(t, err)
	if len(created.Items) != 1 || created.Items[0].Role != d.Owner {
		t.Fatalf("new account owner projection: %+v", created)
	}

	require(t, orgService.CreateOrganization(ctx, selfService, "create-self-service", "self-service", profile))
	require(t, store.Read(ctx, func(r app.Reader) error {
		user, err := r.User(selfService.UserID)
		if err != nil {
			return err
		}
		if len(user.Organizations) != 1 || user.Organizations[0].Role != d.Owner || !user.Organizations[0].Active {
			return fmt.Errorf("owner membership not persisted exactly once: %+v", user.Organizations)
		}
		return nil
	}))

	// Simulate a database from before owner memberships were persisted.
	require(t, store.Write(ctx, func(tx app.Transaction) error {
		return tx.InsertOrganization(organizations.Organization{
			ID: "legacy", OwnerUserID: manager.UserID, Profile: profile, CreatedAt: clock, Version: 1,
		})
	}))
	_, err = db.Collection("schemaVersions").UpdateOne(ctx, bson.M{"_id": "b00"}, bson.M{"$set": bson.M{"version": 2}})
	require(t, err)
	require(t, ApplySchema(ctx, db))
	require(t, ApplySchema(ctx, db))
	require(t, CheckSchema(ctx, db))
	require(t, store.Read(ctx, func(r app.Reader) error {
		user, err := r.User(manager.UserID)
		if err != nil {
			return err
		}
		role, active := user.Membership("legacy")
		if len(user.Organizations) != 3 || !active || role.Role != d.Owner {
			return fmt.Errorf("legacy membership migration lost or duplicated grants: %+v", user.Organizations)
		}
		return nil
	}))

	wantError(t, orgService.CreateOrganization(ctx, d.Principal{UserID: "unverified", VerifiedEmail: "unverified@example.test"}, "unverified-req", "unverified-org", profile), d.ErrDenied)
	require(t, orgService.CreateOrganization(ctx, owner, "provision-north", "north", profile))
	require(t, orgService.CreateOrganization(ctx, owner, "provision-north", "north", profile))
	require(t, orgService.CreateOrganization(ctx, owner, "provision-south", "south", profile))
	require(t, workshopService.SaveWorkshop(ctx, owner, "new-n1", "north", "north-1", profile, true))
	require(t, workshopService.SaveWorkshop(ctx, owner, "new-n2", "north", "north-2", profile, true))
	require(t, workshopService.SaveWorkshop(ctx, owner, "new-s1", "south", "south-1", profile, true))
	wantError(t, workshopService.SaveWorkshop(ctx, manager, "wrong-s1", "north", "south-1", profile, false), d.ErrNotFound)
	list, err := workshopService.ListWorkshops(ctx, manager, "north", "", false)
	require(t, err)
	if len(list.Items) != 1 || list.Items[0].Role != d.Manager {
		t.Fatalf("wrong north projection: %+v", list)
	}
	list, err = workshopService.ListWorkshops(ctx, manager, "south", "", false)
	require(t, err)
	if len(list.Items) != 1 || list.Items[0].Role != d.Admin {
		t.Fatalf("wrong south projection: %+v", list)
	}

	assignment := []d.Assignment{{WorkshopID: "north-1", Role: d.Viewer}}
	require(t, identityService.Invite(ctx, owner, "invite-viewer", "north", "viewer-invite", " VIEWER@EXAMPLE.TEST ", d.Member, assignment))
	wantError(t, identityService.Invite(ctx, owner, "duplicate-viewer", "north", "duplicate-invite", "viewer@example.test", d.Member, assignment), d.ErrConflict)
	wantError(t, identityService.AcceptInvitation(ctx, d.Principal{UserID: "stranger", VerifiedEmail: "stranger@example.test"}, "forged", "north", "viewer-invite"), d.ErrNotFound)

	race := func(first, second func() error) {
		t.Helper()
		start := make(chan struct{})
		results := make(chan error, 2)
		var group sync.WaitGroup
		for _, run := range []func() error{first, second} {
			group.Add(1)
			go func(run func() error) { defer group.Done(); <-start; results <- run() }(run)
		}
		close(start)
		group.Wait()
		a, b := <-results, <-results
		if !((a == nil && errors.Is(b, d.ErrConflict)) || (b == nil && errors.Is(a, d.ErrConflict))) {
			t.Fatalf("expected one commit and one conflict, got %v / %v", a, b)
		}
	}
	race(func() error {
		return identityService.AcceptInvitation(ctx, viewer, "accept-a", "north", "viewer-invite")
	},
		func() error {
			return identityService.AcceptInvitation(ctx, viewer, "accept-b", "north", "viewer-invite")
		})
	wantError(t, identityService.AcceptInvitation(ctx, viewer, "replay", "north", "viewer-invite"), d.ErrConflict)
	wantError(t, identityService.Assign(ctx, manager, "elevate", "north", "north-1", viewer.UserID, d.Manager, true), d.ErrDenied)
	require(t, identityService.Assign(ctx, manager, "delegate", "north", "north-1", viewer.UserID, d.Mechanic, true))
	wantError(t, identityService.RevokeMember(ctx, manager, "remove-owner", "south", owner.UserID), d.ErrDenied)
	require(t, identityService.Invite(ctx, owner, "invite-expire", "north", "expired-invite", "expired@example.test", d.Member, assignment))
	clock = clock.Add(8 * 24 * time.Hour)
	wantError(t, identityService.AcceptInvitation(ctx, d.Principal{UserID: "expired", VerifiedEmail: "expired@example.test"}, "late", "north", "expired-invite"), d.ErrConflict)
	require(t, identityService.RevokeMember(ctx, owner, "revoke-manager", "north", manager.UserID))
	_, err = workshopService.ListWorkshops(ctx, manager, "north", "", false)
	wantError(t, err, d.ErrNotFound)
	list, err = workshopService.ListWorkshops(ctx, manager, "south", "", false)
	require(t, err)
	if len(list.Items) != 1 {
		t.Fatalf("independent access was lost: %+v", list)
	}

	race(func() error {
		return workshopService.ArchiveWorkshop(ctx, owner, "archive-1", "north", "north-1", true)
	},
		func() error {
			return workshopService.ArchiveWorkshop(ctx, owner, "archive-2", "north", "north-2", true)
		})
	race(func() error { return orgService.CreateOrganization(ctx, owner, "new-owner-1", "contested", profile) },
		func() error { return orgService.CreateOrganization(ctx, manager, "new-owner-2", "contested", profile) })

	err = store.Write(ctx, func(tx app.Transaction) error {
		workshop, err := tx.Workshop("south", "south-1")
		if err != nil {
			return err
		}
		workshop.Archived = true
		if err = tx.SaveWorkshop(workshop); err != nil {
			return err
		}
		return tx.AppendEvent(access.Event{ID: "delegate", OrganizationID: "south"})
	})
	wantError(t, err, d.ErrConflict)
	require(t, store.Read(ctx, func(r app.Reader) error {
		event, err := one[access.Event](repository{db: db, ctx: ctx}, "auditEvents", bson.M{"id": "delegate"})
		if err != nil || event.ActorID != manager.UserID {
			return fmt.Errorf("attribution missing: %+v %v", event, err)
		}
		workshop, err := r.Workshop("south", "south-1")
		if err == nil && workshop.Archived {
			return errors.New("partial workshop write survived rollback")
		}
		return err
	}))
	wantError(t, store.Write(ctx, func(tx app.Transaction) error {
		return tx.SaveUser(d.User{ID: "duplicate-email", Email: "viewer@example.test"})
	}), d.ErrConflict)
	_, err = db.Collection("users").InsertOne(ctx, bson.M{"id": "malformed", "email": "malformed@example.test", "version": 1, "organizations": bson.A{
		bson.M{"organizationid": "north", "role": "member", "active": true}, bson.M{"organizationid": "north", "role": "member", "active": false},
	}})
	var invalid mongo.WriteException
	if !errors.As(err, &invalid) || !invalid.HasErrorCode(121) {
		t.Fatalf("expected nested membership validator failure, got %v", err)
	}
	var plan struct {
		ExecutionStats struct {
			Returned int `bson:"nReturned"`
			Keys     int `bson:"totalKeysExamined"`
		} `bson:"executionStats"`
	}
	require(t, db.RunCommand(ctx, bson.D{{Key: "explain", Value: bson.D{
		{Key: "find", Value: "users"},
		{Key: "filter", Value: bson.M{"organizations": bson.M{"$elemMatch": bson.M{"organizationid": "south", "role": "admin"}}}},
		{Key: "hint", Value: "organization_role"},
	}}, {Key: "verbosity", Value: "executionStats"}}).Decode(&plan))
	if plan.ExecutionStats.Returned != 1 || plan.ExecutionStats.Keys != 1 {
		t.Fatalf("unexpected indexed query stats: %+v", plan)
	}
}
