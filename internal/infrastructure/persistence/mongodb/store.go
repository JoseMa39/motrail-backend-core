package mongodb

import (
	"context"
	"errors"

	a "github.com/JoseMa39/motrail-backend-core/internal/application/access"
	"github.com/JoseMa39/motrail-backend-core/internal/domain/access"
	d "github.com/JoseMa39/motrail-backend-core/internal/domain/identity"
	"github.com/JoseMa39/motrail-backend-core/internal/domain/organizations"
	"github.com/JoseMa39/motrail-backend-core/internal/domain/workshops"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readconcern"
	"go.mongodb.org/mongo-driver/v2/mongo/writeconcern"
)

type Store struct{ DB *mongo.Database }
type repository struct {
	db  *mongo.Database
	ctx context.Context
}

func (s Store) transaction(ctx context.Context, run func(repository) error) error {
	session, err := s.DB.Client().StartSession()
	if err != nil {
		return err
	}
	defer session.EndSession(ctx)
	_, err = session.WithTransaction(ctx, func(ctx context.Context) (any, error) {
		return nil, run(repository{db: s.DB, ctx: ctx})
	}, options.Transaction().SetReadConcern(readconcern.Snapshot()).SetWriteConcern(writeconcern.Majority()))
	return translate(err)
}

func (s Store) Read(ctx context.Context, run func(a.Reader) error) error {
	return s.transaction(ctx, func(r repository) error { return run(r) })
}
func (s Store) Write(ctx context.Context, run func(a.Transaction) error) error {
	return s.transaction(ctx, func(r repository) error { return run(r) })
}

func translate(err error) error {
	switch {
	case errors.Is(err, mongo.ErrNoDocuments):
		return d.ErrNotFound
	case mongo.IsDuplicateKeyError(err):
		return d.ErrConflict
	default:
		return err
	}
}
func one[T any](r repository, collection string, filter bson.M) (value T, err error) {
	err = translate(r.db.Collection(collection).FindOne(r.ctx, filter).Decode(&value))
	return
}
func many[T any](r repository, collection string, filter bson.M, after string, limit int) (values []T, err error) {
	if after != "" {
		filter["id"] = bson.M{"$gt": after}
	}
	cursor, err := r.db.Collection(collection).Find(r.ctx, filter, options.Find().SetSort(bson.D{{Key: "id", Value: 1}}).SetLimit(int64(limit)))
	if err != nil {
		return nil, err
	}
	defer cursor.Close(r.ctx)
	err = cursor.All(r.ctx, &values)
	return
}
func (r repository) User(id string) (d.User, error) { return one[d.User](r, "users", bson.M{"id": id}) }
func (r repository) UserByEmail(email string) (d.User, error) {
	return one[d.User](r, "users", bson.M{"email": email})
}
func (r repository) Organization(id string) (organizations.Organization, error) {
	return one[organizations.Organization](r, "organizations", bson.M{"id": id})
}
func (r repository) Workshop(org, id string) (workshops.Workshop, error) {
	return one[workshops.Workshop](r, "workshops", bson.M{"organizationid": org, "id": id})
}
func (r repository) Invitation(org, id string) (d.Invitation, error) {
	return one[d.Invitation](r, "invitations", bson.M{"organizationid": org, "id": id})
}
func (r repository) PendingInvitation(org, email string) (d.Invitation, error) {
	return one[d.Invitation](r, "invitations", bson.M{"organizationid": org, "email": email, "status": "pending"})
}
func (r repository) Event(id string) (access.Event, error) {
	return one[access.Event](r, "auditEvents", bson.M{"id": id})
}
func (r repository) Organizations(user d.User, after string, limit int) ([]organizations.Organization, error) {
	ids := make([]string, 0, len(user.Organizations))
	for _, parent := range user.Organizations {
		if parent.Active && (parent.Role == d.Member || parent.Role == d.Admin) {
			ids = append(ids, parent.OrganizationID)
		}
	}
	return many[organizations.Organization](r, "organizations", bson.M{"$or": bson.A{bson.M{"owneruserid": user.ID}, bson.M{"id": bson.M{"$in": ids}}}}, after, limit)
}
func (r repository) Workshops(org, after string, limit int) ([]workshops.Workshop, error) {
	return many[workshops.Workshop](r, "workshops", bson.M{"organizationid": org}, after, limit)
}
func (r repository) Invitations(org, after string, limit int) ([]d.Invitation, error) {
	return many[d.Invitation](r, "invitations", bson.M{"organizationid": org}, after, limit)
}
func (r repository) Members(org, after string, limit int) ([]d.User, error) {
	organization, err := r.Organization(org)
	if err != nil {
		return nil, err
	}
	return many[d.User](r, "users", bson.M{"$or": bson.A{bson.M{"id": organization.OwnerUserID}, bson.M{"organizations": bson.M{"$elemMatch": bson.M{"organizationid": org}}}}}, after, limit)
}
func (r repository) ActiveWorkshopCount(org string) (int64, error) {
	return r.db.Collection("workshops").CountDocuments(r.ctx, bson.M{"organizationid": org, "archived": false})
}
func (r repository) increment(collection string, filter bson.M) error {
	result, err := r.db.Collection(collection).UpdateOne(r.ctx, filter, bson.M{"$inc": bson.M{"version": 1}})
	if err == nil && result.MatchedCount != 1 {
		return d.ErrConflict
	}
	return err
}
func (r repository) LockOrganization(id string) error {
	return r.increment("organizations", bson.M{"id": id})
}
func (r repository) LockUser(user d.User) error {
	return r.increment("users", bson.M{"id": user.ID, "version": user.Version})
}
func (r repository) insert(collection string, value any) error {
	_, err := r.db.Collection(collection).InsertOne(r.ctx, value)
	return translate(err)
}
func (r repository) replace(collection string, filter bson.M, value any, upsert bool) error {
	result, err := r.db.Collection(collection).ReplaceOne(r.ctx, filter, value, options.Replace().SetUpsert(upsert))
	if err == nil && result.MatchedCount == 0 && result.UpsertedCount == 0 {
		return d.ErrConflict
	}
	return translate(err)
}
func (r repository) InsertOrganization(org organizations.Organization) error {
	return r.insert("organizations", org)
}
func (r repository) UpdateOrganization(org organizations.Organization) error {
	org.Version++
	return r.replace("organizations", bson.M{"id": org.ID, "version": org.Version}, org, false)
}
func (r repository) SaveWorkshop(workshop workshops.Workshop) error {
	return r.replace("workshops", bson.M{"id": workshop.ID, "organizationid": workshop.OrganizationID}, workshop, true)
}
func (r repository) SaveInvitation(invite d.Invitation) error {
	return r.replace("invitations", bson.M{"id": invite.ID, "organizationid": invite.OrganizationID}, invite, true)
}
func (r repository) SaveUser(user d.User) error {
	expected := user.Version
	user.Version++
	if expected == 0 {
		return r.insert("users", user)
	}
	return r.replace("users", bson.M{"id": user.ID, "version": expected}, user, false)
}
func (r repository) AppendEvent(event access.Event) error { return r.insert("auditEvents", event) }
