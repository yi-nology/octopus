package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/oekit/concurrency/async"
	hmetrics "github.com/oekit/hertz/metrics"

	"github.com/yi-nology/octopus-v2/internal/kernel/clock"
	"github.com/yi-nology/octopus-v2/internal/kernel/id"
	channelcatalog "github.com/yi-nology/octopus-v2/internal/modules/channel/adapter/catalog"
	channelmysql "github.com/yi-nology/octopus-v2/internal/modules/channel/adapter/mysql"
	channelsecretx "github.com/yi-nology/octopus-v2/internal/modules/channel/adapter/secretx"
	channelapp "github.com/yi-nology/octopus-v2/internal/modules/channel/app"
	channelhttp "github.com/yi-nology/octopus-v2/internal/modules/channel/transport/http"
	deliverymysql "github.com/yi-nology/octopus-v2/internal/modules/delivery/adapter/mysql"
	"github.com/yi-nology/octopus-v2/internal/modules/delivery/adapter/notifier"
	"github.com/yi-nology/octopus-v2/internal/modules/delivery/adapter/worker"
	deliveryapp "github.com/yi-nology/octopus-v2/internal/modules/delivery/app"
	"github.com/yi-nology/octopus-v2/internal/modules/delivery/domain"
	deliveryhttp "github.com/yi-nology/octopus-v2/internal/modules/delivery/transport/http"
	templatemysql "github.com/yi-nology/octopus-v2/internal/modules/template/adapter/mysql"
	templateapp "github.com/yi-nology/octopus-v2/internal/modules/template/app"
	templatehttp "github.com/yi-nology/octopus-v2/internal/modules/template/transport/http"
	"github.com/yi-nology/octopus-v2/internal/platform/auth"
	"github.com/yi-nology/octopus-v2/internal/platform/config"
	"github.com/yi-nology/octopus-v2/internal/platform/database"
	"github.com/yi-nology/octopus-v2/internal/platform/httpserver"
)

func main() {
	cfgPath := flag.String("config", "etc/config-local.yaml", "config file")
	flag.Parse()

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		slog.Error("load config", "error", err)
		os.Exit(1)
	}
	if cfg.Database.Driver == "sqlite" {
		_ = os.MkdirAll("data", 0o755)
	}
	db, err := database.Open(cfg.Database)
	if err != nil {
		slog.Error("open database", "error", err)
		os.Exit(1)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()

	cipher, err := channelsecretx.NewCipher(cfg.Encryption.Key, cfg.Encryption.OldKeys)
	if err != nil {
		slog.Error("init cipher", "error", err)
		os.Exit(1)
	}

	channelRepo := channelmysql.NewRepository(db)
	templateRepo := templatemysql.NewRepository(db)
	deliveryRepo := deliverymysql.NewRepository(db)
	catalog := channelcatalog.NewStatic()

	channelApp := channelapp.New(channelRepo, cipher, catalog, id.NewULID(), clock.System{})
	templateApp := templateapp.New(templateRepo, id.NewULID(), clock.System{})
	notif := notifier.NewNoop()
	deliveryApp := deliveryapp.New(deliveryRepo, deliveryRepo, channelApp, templateApp, notif,
		id.NewULID(), clock.System{}, domain.RetryPolicy{
			MaxAttempts: cfg.Outbox.MaxAttempts, Base: time.Second, Max: 5 * time.Minute,
		})

	h := httpserver.New(cfg.Server)
	h.Use(auth.Middleware(cfg.Auth))
	hmetrics.InitAndRegister("octopus-v2", h)

	channelhttp.New(channelApp, catalog).Register(h)
	templatehttp.New(templateApp).Register(h)
	deliveryhttp.New(deliveryApp).Register(h)

	h.GET("/healthz", func(_ context.Context, c *app.RequestContext) {
		httpserver.OK(c, map[string]string{"status": "ok"})
	})
	h.GET("/readyz", func(ctx context.Context, c *app.RequestContext) {
		if err := sqlDB.PingContext(ctx); err != nil {
			c.JSON(503, map[string]any{"data": nil, "error": map[string]string{"code": "not_ready", "message": err.Error()}})
			return
		}
		httpserver.OK(c, map[string]string{"status": "ready"})
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	w := worker.New(deliveryApp, deliveryRepo, cfg.Outbox, clock.System{})
	async.Supervise(ctx, w.Run, async.WithTask("outbox-worker"))

	h.Spin()
}
