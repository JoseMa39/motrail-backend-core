package main

import (
	"context"
	"flag"
	"log"
	"time"

	application "github.com/JoseMa39/motrail-backend-core/internal/application/access"
	usecase "github.com/JoseMa39/motrail-backend-core/internal/application/organizations"
	organizations "github.com/JoseMa39/motrail-backend-core/internal/domain/organizations"
	"github.com/JoseMa39/motrail-backend-core/internal/infrastructure/config"
	persistence "github.com/JoseMa39/motrail-backend-core/internal/infrastructure/persistence/mongodb"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func main() {
	request := flag.String("request-id", "", "Stable provisioning request ID")
	organization := flag.String("organization-id", "", "Stable organization ID")
	owner := flag.String("owner-id", "", "Existing verified global user ID")
	name := flag.String("name", "", "Organization display name")
	flag.Parse()
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	client, err := mongo.Connect(options.Client().ApplyURI(cfg.MongoURI))
	if err != nil {
		log.Fatal("invalid MongoDB client configuration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	defer client.Disconnect(ctx)
	db := client.Database(cfg.Database)
	if err = persistence.CheckSchema(ctx, db); err != nil {
		log.Fatal("MongoDB schema check failed")
	}
	service := usecase.Service{Scope: application.Scope{Store: persistence.Store{DB: db}}}
	if err = service.Provision(ctx, *request, *organization, *owner, organizations.Profile{Name: *name}); err != nil {
		log.Fatalf("Provisioning failed: %v", err)
	}
	log.Print("Organization provisioning recorded")
}
