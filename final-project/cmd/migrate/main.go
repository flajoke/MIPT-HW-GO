package main

import (
	"cashcraft/internal/config"
	"cashcraft/internal/storage"
	"cashcraft/migrations"
	"context"
	"github.com/pressly/goose/v3"
	"log"
	"os"
	"time"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	db, e := storage.Open(ctx, config.DatabaseURL())
	if e != nil {
		log.Fatal(e)
	}
	defer db.Close()
	goose.SetBaseFS(migrations.FS)
	if e = goose.SetDialect("postgres"); e != nil {
		log.Fatal(e)
	}
	command := "up"
	if len(os.Args) > 1 {
		command = os.Args[1]
	}
	switch command {
	case "up":
		e = goose.UpContext(ctx, db, ".")
	case "status":
		e = goose.StatusContext(ctx, db, ".")
	default:
		log.Fatal("use migrate up|status")
	}
	if e != nil {
		log.Fatal(e)
	}
}
