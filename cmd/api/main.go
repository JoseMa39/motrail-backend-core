package main

import (
	"context"
	"errors"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/JoseMa39/motrail-backend-core/internal/config"
	transport "github.com/JoseMa39/motrail-backend-core/internal/controllers/http"
	persistence "github.com/JoseMa39/motrail-backend-core/internal/infrastructure/persistence/mongodb"
	"github.com/JoseMa39/motrail-backend-core/internal/server"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func run() error {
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
	router := transport.NewRouter(func(ctx context.Context) error {
		if err := client.Ping(ctx, nil); err != nil {
			return err
		}
		return persistence.CheckSchema(ctx, db)
	})
	return server.Run(shutdown, cfg.Address, router)
}
func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
