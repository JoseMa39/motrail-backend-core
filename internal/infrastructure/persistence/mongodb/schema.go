package mongodb

import (
	"context"
	"errors"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func index(name string, unique bool, keys ...string) mongo.IndexModel {
	fields := make(bson.D, 0, len(keys))
	for _, key := range keys {
		fields = append(fields, bson.E{Key: key, Value: 1})
	}
	return mongo.IndexModel{Keys: fields, Options: options.Index().SetName(name).SetUnique(unique)}
}

func distinct(array, field string) bson.M {
	return bson.M{"$eq": bson.A{bson.M{"$size": array}, bson.M{"$size": bson.M{"$setUnion": bson.A{
		bson.M{"$map": bson.M{"input": array, "as": "entry", "in": "$$entry." + field}}, bson.A{},
	}}}}}
}

func EnsureSchema(ctx context.Context, db *mongo.Database) error {
	pending := index("pending_recipient", true, "organizationid", "email")
	pending.Options.SetPartialFilterExpression(bson.M{"status": "pending"})
	indexes := map[string][]mongo.IndexModel{
		"users":         {index("normalized_email", true, "email"), index("organization_role", false, "organizations.organizationid", "organizations.role"), index("workshop_assignment", false, "organizations.workshops.workshopid")},
		"organizations": {index("owner", false, "owneruserid", "id")},
		"workshops":     {index("organization_workshops", false, "organizationid", "id"), index("organization_archive_state", false, "organizationid", "archived")},
		"invitations":   {index("organization_invitations", false, "organizationid", "id"), pending},
		"auditEvents":   nil,
	}
	for collection, models := range indexes {
		required := []string{"id"}
		if collection == "organizations" {
			required = append(required, "owneruserid", "version")
		}
		if collection == "workshops" || collection == "invitations" || collection == "auditEvents" {
			required = append(required, "organizationid")
		}
		fields := bson.M{"id": bson.M{"bsonType": "string", "minLength": 1}}
		validator := bson.M{"$jsonSchema": bson.M{"bsonType": "object", "required": required, "properties": fields}}
		if collection == "users" {
			required = append(required, "email", "version")
			validator["$jsonSchema"].(bson.M)["required"] = required
			fields["email"] = bson.M{"bsonType": "string", "minLength": 1}
			// The Go driver encodes a nil slice as null. Treat it as empty for identity-only users.
			organizations := bson.M{"$ifNull": bson.A{"$organizations", bson.A{}}}
			fields["organizations"] = bson.M{"bsonType": bson.A{"array", "null"}, "maxItems": 100,
				"items": bson.M{"bsonType": "object", "required": bson.A{"organizationid", "role", "active"}, "properties": bson.M{
					"role": bson.M{"enum": bson.A{"owner", "admin", "member"}}, "active": bson.M{"bsonType": "bool"},
					"workshops": bson.M{"bsonType": bson.A{"array", "null"}, "maxItems": 100, "items": bson.M{"bsonType": "object", "required": bson.A{"workshopid", "role", "active"}, "properties": bson.M{
						"role": bson.M{"enum": bson.A{"manager", "mechanic", "receptionist", "viewer"}}, "active": bson.M{"bsonType": "bool"},
					}}},
				}},
			}
			validator["$expr"] = bson.M{"$let": bson.M{"vars": bson.M{"orgs": organizations}, "in": bson.M{"$and": bson.A{
				distinct("$$orgs", "organizationid"),
				bson.M{"$allElementsTrue": bson.A{bson.M{"$map": bson.M{"input": "$$orgs", "as": "parent", "in": bson.M{"$let": bson.M{
					"vars": bson.M{"assignments": bson.M{"$ifNull": bson.A{"$$parent.workshops", bson.A{}}}}, "in": distinct("$$assignments", "workshopid"),
				}}}}}},
			}}}}
		}
		err := db.CreateCollection(ctx, collection, options.CreateCollection().SetValidator(validator))
		if err != nil {
			var command mongo.CommandError
			if !errors.As(err, &command) || command.Code != 48 {
				return err
			}
			err = db.RunCommand(ctx, bson.D{{Key: "collMod", Value: collection}, {Key: "validator", Value: validator}}).Err()
			if err != nil {
				return err
			}
		}
		if _, err = db.Collection(collection).Indexes().CreateMany(ctx, append(models, index("application_id", true, "id"))); err != nil {
			return err
		}
	}
	return nil
}

const schemaVersion = 3

func ApplySchema(ctx context.Context, db *mongo.Database) error {
	if err := EnsureSchema(ctx, db); err != nil {
		return err
	}
	for _, collection := range []string{"authTickets", "authSessions"} {
		if _, err := db.Collection(collection).Indexes().CreateOne(ctx, mongo.IndexModel{
			Keys:    bson.D{{Key: "expiresat", Value: 1}},
			Options: options.Index().SetName("authentication_expiry").SetExpireAfterSeconds(0),
		}); err != nil {
			return err
		}
	}

	var marker struct{ Version int }
	err := db.Collection("schemaVersions").FindOne(ctx, bson.M{"_id": "b00"}).Decode(&marker)
	if err != nil && !errors.Is(err, mongo.ErrNoDocuments) {
		return err
	}
	if marker.Version > schemaVersion {
		return errors.New("incompatible MongoDB schema version")
	}
	if marker.Version < 3 {
		if err := backfillOwnerMemberships(ctx, db); err != nil {
			return err
		}
	}

	_, err = db.Collection("schemaVersions").UpdateOne(ctx, bson.M{"_id": "b00"}, bson.M{"$set": bson.M{"version": schemaVersion}}, options.UpdateOne().SetUpsert(true))
	return err
}

func CheckSchema(ctx context.Context, db *mongo.Database) error {
	var marker struct{ Version int }
	err := db.Collection("schemaVersions").FindOne(ctx, bson.M{"_id": "b00"}).Decode(&marker)
	if err != nil {
		return err
	}
	if marker.Version != schemaVersion {
		return errors.New("incompatible MongoDB schema version")
	}
	return nil
}
