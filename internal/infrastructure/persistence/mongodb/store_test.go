package mongodb

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	app "github.com/JoseMa39/motrail-backend-core/internal/application/access"
	d "github.com/JoseMa39/motrail-backend-core/internal/domain/access"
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
	svc := app.Service{Store: store, Clock: func() time.Time { return clock }}
	profile := d.Profile{Name: "Synthetic workshop"}
	owner := d.Principal{UserID: "owner"}
	manager := d.Principal{UserID: "manager"}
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

	wantError(t, svc.Provision(ctx, "unverified-req", "unverified-org", "unverified", profile), d.ErrDenied)
	require(t, svc.Provision(ctx, "provision-north", "north", owner.UserID, profile))
	require(t, svc.Provision(ctx, "provision-north", "north", owner.UserID, profile))
	require(t, svc.Provision(ctx, "provision-south", "south", owner.UserID, profile))
	require(t, svc.SaveWorkshop(ctx, owner, "new-n1", "north", "north-1", profile, true))
	require(t, svc.SaveWorkshop(ctx, owner, "new-n2", "north", "north-2", profile, true))
	require(t, svc.SaveWorkshop(ctx, owner, "new-s1", "south", "south-1", profile, true))
	wantError(t, svc.SaveWorkshop(ctx, manager, "wrong-s1", "north", "south-1", profile, false), d.ErrNotFound)
	list, err := svc.ListWorkshops(ctx, manager, "north", "", false)
	require(t, err)
	if len(list.Items) != 1 || list.Items[0].Role != d.Manager {
		t.Fatalf("wrong north projection: %+v", list)
	}
	list, err = svc.ListWorkshops(ctx, manager, "south", "", false)
	require(t, err)
	if len(list.Items) != 1 || list.Items[0].Role != d.Admin {
		t.Fatalf("wrong south projection: %+v", list)
	}

	assignment := []d.Assignment{{WorkshopID: "north-1", Role: d.Viewer}}
	require(t, svc.Invite(ctx, owner, "invite-viewer", "north", "viewer-invite", " VIEWER@EXAMPLE.TEST ", d.Member, assignment))
	wantError(t, svc.Invite(ctx, owner, "duplicate-viewer", "north", "duplicate-invite", "viewer@example.test", d.Member, assignment), d.ErrConflict)
	wantError(t, svc.AcceptInvitation(ctx, d.Principal{UserID: "stranger", VerifiedEmail: "stranger@example.test"}, "forged", "north", "viewer-invite"), d.ErrNotFound)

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
	race(func() error { return svc.AcceptInvitation(ctx, viewer, "accept-a", "north", "viewer-invite") },
		func() error { return svc.AcceptInvitation(ctx, viewer, "accept-b", "north", "viewer-invite") })
	wantError(t, svc.AcceptInvitation(ctx, viewer, "replay", "north", "viewer-invite"), d.ErrConflict)
	wantError(t, svc.Assign(ctx, manager, "elevate", "north", "north-1", viewer.UserID, d.Manager, true), d.ErrDenied)
	require(t, svc.Assign(ctx, manager, "delegate", "north", "north-1", viewer.UserID, d.Mechanic, true))
	wantError(t, svc.RevokeMember(ctx, manager, "remove-owner", "south", owner.UserID), d.ErrDenied)
	require(t, svc.Invite(ctx, owner, "invite-expire", "north", "expired-invite", "expired@example.test", d.Member, assignment))
	clock = clock.Add(8 * 24 * time.Hour)
	wantError(t, svc.AcceptInvitation(ctx, d.Principal{UserID: "expired", VerifiedEmail: "expired@example.test"}, "late", "north", "expired-invite"), d.ErrConflict)
	require(t, svc.RevokeMember(ctx, owner, "revoke-manager", "north", manager.UserID))
	_, err = svc.ListWorkshops(ctx, manager, "north", "", false)
	wantError(t, err, d.ErrNotFound)
	list, err = svc.ListWorkshops(ctx, manager, "south", "", false)
	require(t, err)
	if len(list.Items) != 1 {
		t.Fatalf("independent access was lost: %+v", list)
	}

	race(func() error { return svc.ArchiveWorkshop(ctx, owner, "archive-1", "north", "north-1", true) },
		func() error { return svc.ArchiveWorkshop(ctx, owner, "archive-2", "north", "north-2", true) })
	race(func() error { return svc.Provision(ctx, "new-owner-1", "contested", owner.UserID, profile) },
		func() error { return svc.Provision(ctx, "new-owner-2", "contested", manager.UserID, profile) })

	err = store.Write(ctx, func(tx app.Transaction) error {
		workshop, err := tx.Workshop("south", "south-1")
		if err != nil {
			return err
		}
		workshop.Archived = true
		if err = tx.SaveWorkshop(workshop); err != nil {
			return err
		}
		return tx.AppendEvent(d.Event{ID: "delegate", OrganizationID: "south"})
	})
	wantError(t, err, d.ErrConflict)
	require(t, store.Read(ctx, func(r app.Reader) error {
		event, err := one[d.Event](repository{db: db, ctx: ctx}, "auditEvents", bson.M{"id": "delegate"})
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
