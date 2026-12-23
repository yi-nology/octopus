package main

import (
	"flag"
	"os"
	"strings"

	oekitconfig "github.com/oekit/core/config"
	"github.com/oekit/logx"

	"github.com/yi-nology/octopus/internal/platform/config"
	"github.com/yi-nology/octopus/internal/platform/database"
	"github.com/yi-nology/octopus/migrations"
)

func main() {
	logx.UseSlog("octopus-migrate")
	defaultEnv := "local"
	if v := strings.TrimSpace(os.Getenv("OCTOPUS_ENV")); v != "" {
		defaultEnv = v
	}
	env := flag.String("env", defaultEnv, "config environment: etc/config-{env}.yaml (local, prod)")
	flag.Parse()
	oekitconfig.LoadDotEnv()
	cfg, err := config.Load(*env)
	if err != nil {
		logx.Error("load config", logx.ErrKey, err)
		os.Exit(1)
	}
	db, err := database.Open(cfg.Database)
	if err != nil {
		logx.Error("open database", logx.ErrKey, err)
		os.Exit(1)
	}
	if err := database.Migrate(db, migrations.All()); err != nil {
		logx.Error("migrate database", logx.ErrKey, err)
		os.Exit(1)
	}
	logx.Info("migrations applied")
}
