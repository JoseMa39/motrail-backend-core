package main

import (
	"context"
	"log"
	"time"

	"github.com/JoseMa39/motrail-backend-core/internal/infrastructure/config"
	persistence "github.com/JoseMa39/motrail-backend-core/internal/infrastructure/persistence/mongodb"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	client, err := mongo.Connect(options.Client().ApplyURI(cfg.MongoURI))
	if err != nil {
		log.Fatal("invalid MongoDB client configuration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	defer client.Disconnect(ctx)
	if err = persistence.ApplySchema(ctx, client.Database(cfg.Database)); err != nil {
		log.Fatal("MongoDB schema setup failed; check the target and database privileges")
	}
	log.Print("MongoDB schema version 1 applied")
}
