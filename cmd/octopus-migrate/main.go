package main

import (
	"flag"
	"log"

	"github.com/yi-nology/octopus-v2/internal/platform/config"
	"github.com/yi-nology/octopus-v2/internal/platform/database"
	"github.com/yi-nology/octopus-v2/migrations"
)

func main() {
	cfgPath := flag.String("config", "etc/config-local.yaml", "config")
	flag.Parse()
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		log.Fatal(err)
	}
	db, err := database.Open(cfg.Database)
	if err != nil {
		log.Fatal(err)
	}
	if err := database.Migrate(db, migrations.All()); err != nil {
		log.Fatal(err)
	}
	log.Println("migrations applied")
}
