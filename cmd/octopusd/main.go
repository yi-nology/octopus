package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	hlog "github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/oekit/concurrency/async"
	oekitconfig "github.com/oekit/core/config"
	oekithertz "github.com/oekit/hertz"
	hmetrics "github.com/oekit/hertz/metrics"
	"github.com/oekit/logx"
	oekitmetrics "github.com/oekit/metrics"
	mwmetrics "github.com/oekit/middleware"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/yi-nology/octopus/internal/kernel/clock"
	"github.com/yi-nology/octopus/internal/kernel/id"
	agentmysql "github.com/yi-nology/octopus/internal/modules/agent/adapter/mysql"
	agentworker "github.com/yi-nology/octopus/internal/modules/agent/adapter/worker"
	agentapp "github.com/yi-nology/octopus/internal/modules/agent/app"
	agenthttp "github.com/yi-nology/octopus/internal/modules/agent/transport/http"
	apikeymysql "github.com/yi-nology/octopus/internal/modules/apikey/adapter/mysql"
	apikeyapp "github.com/yi-nology/octopus/internal/modules/apikey/app"
	apikeyhttp "github.com/yi-nology/octopus/internal/modules/apikey/transport/http"
	apikeymiddleware "github.com/yi-nology/octopus/internal/modules/apikey/transport/middleware"
	callbackmysql "github.com/yi-nology/octopus/internal/modules/callback/adapter/mysql"
	callbackapp "github.com/yi-nology/octopus/internal/modules/callback/app"
	callbackhttp "github.com/yi-nology/octopus/internal/modules/callback/transport/http"
	channelmysql "github.com/yi-nology/octopus/internal/modules/channel/adapter/mysql"
	channelsecretx "github.com/yi-nology/octopus/internal/modules/channel/adapter/secretx"
	channelwasm "github.com/yi-nology/octopus/internal/modules/channel/adapter/wasm"
	channelapp "github.com/yi-nology/octopus/internal/modules/channel/app"
	channelhttp "github.com/yi-nology/octopus/internal/modules/channel/transport/http"
	deliverymysql "github.com/yi-nology/octopus/internal/modules/delivery/adapter/mysql"
	deliverywasm "github.com/yi-nology/octopus/internal/modules/delivery/adapter/wasm"
	"github.com/yi-nology/octopus/internal/modules/delivery/adapter/worker"
	deliveryapp "github.com/yi-nology/octopus/internal/modules/delivery/app"
	"github.com/yi-nology/octopus/internal/modules/delivery/domain"
	deliveryhttp "github.com/yi-nology/octopus/internal/modules/delivery/transport/http"
	exthttp "github.com/yi-nology/octopus/internal/modules/ext/transport/http"
	inboxdelivery "github.com/yi-nology/octopus/internal/modules/inbox/adapter/delivery"
	inboxmysql "github.com/yi-nology/octopus/internal/modules/inbox/adapter/mysql"
	inboxworker "github.com/yi-nology/octopus/internal/modules/inbox/adapter/worker"
	inboxapp "github.com/yi-nology/octopus/internal/modules/inbox/app"
	inboxhttp "github.com/yi-nology/octopus/internal/modules/inbox/transport/http"
	ingressdelivery "github.com/yi-nology/octopus/internal/modules/ingress/adapter/delivery"
	ingressmysql "github.com/yi-nology/octopus/internal/modules/ingress/adapter/mysql"
	ingresssource "github.com/yi-nology/octopus/internal/modules/ingress/adapter/source"
	ingressvalidate "github.com/yi-nology/octopus/internal/modules/ingress/adapter/validate"
	ingressworker "github.com/yi-nology/octopus/internal/modules/ingress/adapter/worker"
	ingressapp "github.com/yi-nology/octopus/internal/modules/ingress/app"
	ingresshttp "github.com/yi-nology/octopus/internal/modules/ingress/transport/http"
	mediamysql "github.com/yi-nology/octopus/internal/modules/media/adapter/mysql"
	mediaapp "github.com/yi-nology/octopus/internal/modules/media/app"
	mediahttp "github.com/yi-nology/octopus/internal/modules/media/transport/http"
	receiveagent "github.com/yi-nology/octopus/internal/modules/receive/adapter/agent"
	receivechannel "github.com/yi-nology/octopus/internal/modules/receive/adapter/channelapp"
	receivedelivery "github.com/yi-nology/octopus/internal/modules/receive/adapter/delivery"
	receiveinbox "github.com/yi-nology/octopus/internal/modules/receive/adapter/inbox"
	receiveapp "github.com/yi-nology/octopus/internal/modules/receive/app"
	subscribermysql "github.com/yi-nology/octopus/internal/modules/subscriber/adapter/mysql"
	subscriberapp "github.com/yi-nology/octopus/internal/modules/subscriber/app"
	subscriberhttp "github.com/yi-nology/octopus/internal/modules/subscriber/transport/http"
	templatemysql "github.com/yi-nology/octopus/internal/modules/template/adapter/mysql"
	templateapp "github.com/yi-nology/octopus/internal/modules/template/app"
	templatehttp "github.com/yi-nology/octopus/internal/modules/template/transport/http"
	"github.com/yi-nology/octopus/internal/platform/auth"
	"github.com/yi-nology/octopus/internal/platform/config"
	"github.com/yi-nology/octopus/internal/platform/database"
	"github.com/yi-nology/octopus/internal/platform/httpserver"
	"github.com/yi-nology/octopus/internal/platform/keyedlimiter"
	"github.com/yi-nology/octopus/internal/platform/spa"
	botwasm "github.com/yi-nology/octopus/pkg/botplugin/wasm"
)

func main() {
	// oekit logx：结构化 JSON 日志（service=octopus）；stdlib slog 默认同步桥接到
	// logx，模块内 slog.Default（如 WASM host）同享 level/service/结构化字段。
	logx.UseSlog("octopus")
	slog.SetDefault(slog.New(logx.SlogHandler(logx.Delegating(""))))
	async.SetPanicHandler(func(ctx context.Context, r any, stack []byte) {
		logx.CtxError(ctx, "goroutine panic recovered", "panic", r, "stack", string(stack))
	})

	defaultEnv := "local"
	if v := strings.TrimSpace(os.Getenv("OCTOPUS_ENV")); v != "" {
		defaultEnv = v
	}
	env := flag.String("env", defaultEnv, "config environment: etc/config-{env}.yaml (local, prod)")
	flag.Parse()
	// 本地可选 .env 覆盖（oekit/core/config：真实环境变量优先，.env 不覆盖已设置项）。
	oekitconfig.LoadDotEnv()

	cfg, err := config.Load(*env)
	if err != nil {
		logx.Error("load config", logx.ErrKey, err)
		os.Exit(1)
	}
	// 日志级别：YAML log.level / LOG_LEVEL 环境变量（env tag + ApplyEnvOverlay）。
	logx.SetDefault(logx.NewSlogLogger("octopus", logx.WithLevel(logx.ParseLogLevelOr(cfg.Log.Level, logx.LevelInfo))))
	// Hertz 框架日志桥接到 logx（结构化字段 / trace_id / 级别统一）；静默客户端不规范读头噪声。
	hlog.SetLogger(oekithertz.NewLogger(logx.Default()))
	hlog.SetSilentMode(true)
	// 墙钟时区启动期解析（fail-fast）：无效 IANA 名直接退出而不是运行时偏移
	loc, err := cfg.Location()
	if err != nil {
		logx.Error("invalid config", logx.ErrKey, err)
		os.Exit(1)
	}
	db, err := database.Open(cfg.Database)
	if err != nil {
		logx.Error("open database", logx.ErrKey, err)
		os.Exit(1)
	}
	sqlDB, err := db.DB()
	if err != nil {
		logx.Error("get sql db", logx.ErrKey, err)
		os.Exit(1)
	}
	defer sqlDB.Close()

	cipher, err := channelsecretx.NewCipher(cfg.Encryption.Key, cfg.Encryption.OldKeys)
	if err != nil {
		logx.Error("init cipher", logx.ErrKey, err)
		os.Exit(1)
	}

	channelRepo := channelmysql.NewRepository(db)
	templateRepo := templatemysql.NewRepository(db)
	deliveryRepo := deliverymysql.NewRepository(db)

	botHost, err := botwasm.New(context.Background(), cfg.Bots.Dir, botwasm.Options{
		MaxInstances: cfg.Bots.MaxInstances,
		MemoryPages:  cfg.Bots.MemoryPages,
		CallTimeout:  cfg.Bots.CallTimeout,
	})
	if err != nil {
		logx.Error("load bot plugins", logx.ErrKey, err)
		os.Exit(1)
	}
	defer botHost.Close(context.Background())
	catalog := channelwasm.NewCatalog(botHost)

	channelApp := channelapp.New(channelRepo, cipher, catalog, id.NewULID(), clock.System{})
	templateApp := templateapp.New(templateRepo, id.NewULID(), clock.System{})
	notif := deliverywasm.NewNotifier(botHost)
	deliveryApp := deliveryapp.New(deliveryRepo, deliveryRepo, channelApp, templateApp, notif,
		id.NewULID(), clock.System{}, domain.RetryPolicy{
			MaxAttempts: cfg.Outbox.MaxAttempts, Base: time.Second, Max: 5 * time.Minute,
		})

	ingestRepo := ingressmysql.NewIngestRepository(db)
	ingestTicketRepo := ingressmysql.NewTicketRepository(db)
	ingressApp := ingressapp.New(ingestRepo, ingestTicketRepo,
		ingresssource.NewRegistry(ingresssource.Prometheus{}, ingresssource.Zeus{}, ingresssource.Agent{}, ingresssource.Generic{}),
		templateApp, ingressdelivery.NewDeliverer(deliveryApp),
		ingressvalidate.NewChecker(channelApp, templateApp),
		id.NewULID(), clock.System{})
	ingestLimiter := keyedlimiter.New[string](20, 120,
		keyedlimiter.WithMaxEntries(10000, 60), keyedlimiter.WithIdleTTL(10*time.Minute))

	agentRepo := agentmysql.NewSessionRepository(db)
	agentApp := agentapp.New(agentRepo, ingressdelivery.NewDeliverer(deliveryApp), id.NewULID(), clock.System{})

	inboxApp := inboxapp.New(inboxmysql.NewItemRepository(db), inboxmysql.NewDigestConfigRepository(db),
		templateApp, inboxdelivery.NewDeliverer(deliveryApp), id.NewULID(), clock.System{})
	subscriberApp := subscriberapp.New(subscribermysql.NewPreferenceRepository(db), clock.System{}).
		WithLocation(loc)
	ingressApp.WithSessionHook(agentApp).
		WithInboxRecorder(inboxApp).
		WithSubscriberResolver(subscriberApp)

	apikeyRepo := apikeymysql.NewRepository(db)
	apikeyApp := apikeyapp.New(apikeyRepo, id.NewULID(), clock.System{})
	apiKeyLimiter := keyedlimiter.New[string](10, 60,
		keyedlimiter.WithMaxEntries(10000, 60), keyedlimiter.WithIdleTTL(10*time.Minute))
	apiKeyMW := apikeymiddleware.New(apikeyApp, apiKeyLimiter)

	// 出站事件回调：投递终态反向通知（best-effort + HMAC 签名）
	callbackApp := callbackapp.New(callbackmysql.NewRepository(db), cipher, channelApp, id.NewULID(), clock.System{})
	deliveryApp.WithTerminalHook(callbackApp)

	// 媒体附件：投递 payload metadata 携带 base64（WASM 出站消费）
	mediaSvc := mediaapp.New(mediamysql.NewRepository(db), id.NewULID(), clock.System{})
	deliveryApp.WithMediaResolver(mediaSvc)

	h := httpserver.New(cfg.Server)
	// 指标中间件先于鉴权：401/403 与免身份入站请求同样计入 HTTP 指标。
	h.Use(mwmetrics.NewPrometheusMetrics(mwmetrics.PrometheusConfig{
		Namespace: "octopus", ServiceName: "octopus",
	}).Middleware())
	h.Use(auth.Middleware(cfg.Auth))
	hmetrics.InitAndRegister("octopus", h)

	channelhttp.New(channelApp, catalog).Register(h)
	templatehttp.New(templateApp).Register(h)
	deliveryhttp.New(deliveryApp).Register(h)
	ingresshttp.New(ingressApp).WithRateLimiter(ingestLimiter).WithAgentAck(agentApp).Register(h)
	agenthttp.New(agentApp).Register(h)
	inboxhttp.New(inboxApp).Register(h)
	subscriberhttp.New(subscriberApp).Register(h)
	apikeyhttp.New(apikeyApp).Register(h)
	callbackhttp.New(callbackApp).Register(h)
	mediahttp.New(mediaSvc).Register(h)
	exthttp.New(deliveryApp, agentApp, apiKeyMW).Register(h)

	// SPA 托管（NoRoute 语义：所有未匹配路径回 index.html；API 路径不受影响）
	h.NoRoute(spa.Handler())

	h.GET("/healthz", func(_ context.Context, c *app.RequestContext) {
		httpserver.OK(c, map[string]string{"status": "ok"})
	})
	h.GET("/readyz", func(ctx context.Context, c *app.RequestContext) {
		if len(catalog.List()) == 0 {
			c.JSON(503, map[string]any{"data": nil, "error": map[string]string{"code": "not_ready", "message": "no bot plugins loaded"}})
			return
		}
		if err := sqlDB.PingContext(ctx); err != nil {
			logx.Warn("readiness check failed", logx.ErrKey, err)
			c.JSON(503, map[string]any{"data": nil, "error": map[string]string{"code": "not_ready", "message": "database unavailable"}})
			return
		}
		httpserver.OK(c, map[string]string{"status": "ready"})
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	w := worker.New(deliveryApp, deliveryRepo, cfg.Outbox, clock.System{})
	escalateW := ingressworker.NewEscalateWorker(ingressApp, 30*time.Second)
	reminderW := agentworker.NewReminderWorker(agentApp, 30*time.Second)
	digestW := inboxworker.NewDigestWorker(inboxApp, time.Hour)
	// 双向 bot：receive-capable 通道各一独占长轮询实例（IM 指令确认 + 收件箱）
	receiveSink := receiveapp.NewSink(
		receiveagent.New(agentApp),
		receivedelivery.New(deliveryApp),
		receiveinbox.New(inboxApp),
		clock.System{},
	)
	receiveMgr := receiveapp.NewManager(botHost, receivechannel.New(channelApp), receiveSink,
		receiveapp.ManagerOptions{})

	workers := []struct {
		name string
		sup  *async.Supervision
	}{
		{"outbox-worker", async.Supervise(ctx, w.Run, async.WithTask("outbox-worker"))},
		{"escalate-worker", async.Supervise(ctx, escalateW.Run, async.WithTask("escalate-worker"))},
		{"agent-reminder-worker", async.Supervise(ctx, reminderW.Run, async.WithTask("agent-reminder-worker"))},
		{"digest-worker", async.Supervise(ctx, digestW.Run, async.WithTask("digest-worker"))},
		{"receive-manager", async.Supervise(ctx, receiveMgr.Run, async.WithTask("receive-manager"))},
	}

	// 独立 metrics 端口（telemetry.metrics_addr，默认 :9090）：运维抓取面与业务
	// 端口分离；registry 与主端口 /metrics 同源（oekit metrics.Registry）。
	// 同步 Listen 让端口占用在启动期 fail-fast（旧实现异步 Supervise 会无限重启掩盖错误）。
	var metricsSrv *http.Server
	if cfg.Telemetry.MetricsAddr != "" {
		ln, lerr := net.Listen("tcp", cfg.Telemetry.MetricsAddr)
		if lerr != nil {
			logx.Error("listen metrics", "addr", cfg.Telemetry.MetricsAddr, logx.ErrKey, lerr)
			os.Exit(1)
		}
		mux := http.NewServeMux()
		mux.Handle("/metrics", promhttp.HandlerFor(oekitmetrics.Registry, promhttp.HandlerOpts{}))
		metricsSrv = &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
		async.GoSafe(func() {
			if err := metricsSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
				logx.Error("metrics server stopped", logx.ErrKey, err)
			}
		})
	}

	h.Spin()

	// HTTP 已排空：停 worker 并等待在途轮次收尾（最多 20s），再由 defer 逆序释放
	// botHost / DB——旧实现不等 worker 直接退出，可能把在途投递/收消息打断在半途。
	stop()
	drainCtx, cancelDrain := context.WithTimeout(context.Background(), 20*time.Second)
	for _, wk := range workers {
		select {
		case <-wk.sup.Done():
			if err := wk.sup.Wait(); err != nil && !errors.Is(err, context.Canceled) {
				logx.Error("worker stopped with error", "task", wk.name, logx.ErrKey, err)
			}
		case <-drainCtx.Done():
			logx.Warn("worker drain timeout", "task", wk.name)
		}
	}
	cancelDrain()
	if metricsSrv != nil {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		if err := metricsSrv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logx.Warn("metrics shutdown failed", logx.ErrKey, err)
		}
		cancel()
	}
	cbCtx, cancelCB := context.WithTimeout(context.Background(), 10*time.Second)
	if err := callbackApp.Wait(cbCtx); err != nil {
		logx.Warn("callback drain timeout", logx.ErrKey, err)
	}
	cancelCB()
}
