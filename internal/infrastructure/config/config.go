package config

import (
	"errors"
	"os"
)

type Config struct{ MongoURI, Database, Address string }

func Load() (Config, error) {
	c := Config{MongoURI: os.Getenv("MOTRAIL_MONGODB_URI"), Database: os.Getenv("MOTRAIL_MONGODB_DATABASE"), Address: os.Getenv("MOTRAIL_HTTP_ADDRESS")}
	if c.MongoURI == "" || c.Database == "" {
		return Config{}, errors.New("MOTRAIL_MONGODB_URI and MOTRAIL_MONGODB_DATABASE are required")
	}
	if c.Address == "" {
		c.Address = "127.0.0.1:8080"
	}
	return c, nil
}
