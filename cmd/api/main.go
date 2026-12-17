package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/JoseMa39/motrail-backend-core/internal/infrastructure/config"
	transport "github.com/JoseMa39/motrail-backend-core/internal/infrastructure/http"
	persistence "github.com/JoseMa39/motrail-backend-core/internal/infrastructure/persistence/mongodb"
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
	server := http.Server{Addr: cfg.Address, Handler: transport.NewRouter(func(ctx context.Context) error {
		if err := client.Ping(ctx, nil); err != nil {
			return err
		}
		return persistence.CheckSchema(ctx, db)
	}), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second}
	done := make(chan error, 1)
	go func() { done <- server.ListenAndServe() }()
	select {
	case err := <-done:
		return err
	case <-shutdown.Done():
		ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		return server.Shutdown(ctx)
	}
}
func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
