package main

import (
	"context"
	"errors"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/JoseMa39/motrail-backend-core/cmd/api/config"
	transport "github.com/JoseMa39/motrail-backend-core/cmd/api/controllers/http"
	"github.com/JoseMa39/motrail-backend-core/cmd/api/server"
	persistence "github.com/JoseMa39/motrail-backend-core/internal/infrastructure/persistence/mongodb"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func run(args []string) error {
	if len(args) > 1 || (len(args) == 1 && args[0] != "schema") {
		return errors.New("usage: api [schema]")
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	client, err := mongo.Connect(options.Client().ApplyURI(cfg.MongoURI))
	if err != nil {
		return errors.New("invalid MongoDB client configuration")
	}
	shutdown, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	defer func() {
		ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if err := client.Disconnect(ctx); err != nil {
			log.Print("MongoDB disconnect failed")
		}
	}()
	db := client.Database(cfg.Database)
	startup, stop := context.WithTimeout(shutdown, 30*time.Second)
	defer stop()
	if len(args) == 1 {
		if err := persistence.ApplySchema(startup, db); err != nil {
			return errors.New("MongoDB schema setup failed; check the target and database privileges")
		}
		log.Print("MongoDB schema applied")
		return nil
	}
	if err := persistence.CheckSchema(startup, db); err != nil {
		return errors.New("MongoDB schema check failed; verify connectivity and run api schema if setup is pending")
	}
	router := transport.NewRouter(func(ctx context.Context) error {
		if err := client.Ping(ctx, nil); err != nil {
			return err
		}
		return persistence.CheckSchema(ctx, db)
	})
	if err := registerAuth(startup, router, db); err != nil {
		return err
	}
	stop()
	return server.Run(shutdown, cfg.Address, router)
}
func main() {
	if err := run(os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}
