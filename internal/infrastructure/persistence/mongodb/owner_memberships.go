package mongodb

import (
	"context"
	"fmt"

	identity "github.com/JoseMa39/motrail-backend-core/internal/domain/identity"
	organizations "github.com/JoseMa39/motrail-backend-core/internal/domain/organizations"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func backfillOwnerMemberships(ctx context.Context, db *mongo.Database) error {
	cursor, err := db.Collection("organizations").Find(ctx, bson.M{}, options.Find().SetProjection(bson.M{"id": 1, "owneruserid": 1, "createdat": 1}))
	if err != nil {
		return err
	}
	defer cursor.Close(ctx)
	store := Store{DB: db}
	for cursor.Next(ctx) {
		var org organizations.Organization
		if err := cursor.Decode(&org); err != nil {
			return err
		}
		err := store.transaction(ctx, func(repo repository) error {
			user, err := repo.User(org.OwnerUserID)
			if err != nil {
				return err
			}
			membership := identity.Membership{
				OrganizationID: org.ID, Role: identity.Owner, Active: true, UpdatedAt: org.CreatedAt,
			}
			for idx, grant := range user.Organizations {
				if grant.OrganizationID != org.ID {
					continue
				}
				if grant.Role == identity.Owner && grant.Active {
					return nil
				}
				membership.Workshops = grant.Workshops
				user.Organizations[idx] = membership
				return repo.SaveUser(user)
			}
			user.Organizations = append(user.Organizations, membership)
			return repo.SaveUser(user)
		})
		if err != nil {
			return fmt.Errorf("backfill owner membership for organization %q: %w", org.ID, err)
		}
	}
	return cursor.Err()
}
