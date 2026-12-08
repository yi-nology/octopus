# octopus-v2 P0 Plan 1 — Foundation + Messaging Core

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 建立可运行的 octopus-v2 内核：config、DB、HTTP、channel/template/delivery/outbox，跑通 `channel → template → send_job → notifier` 链路。Plan 1 用静态 manifest catalog + fake notifier；Plan 2 用 WASM host 替换 fake notifier，业务层不改。

**Architecture:** Vertical Slice + Hexagonal。`internal/platform` 只装配 oekit；`internal/kernel` 提供无业务原语；每个 module 自带 `domain/app/port/adapter/transport`。模块间只依赖对方 `port`。

**Tech Stack:** Go 1.26.12 · Hertz v0.10.6 · oekit core/logx/metrics/tracing/middleware/gormx/pkg/concurrency/hertz · GORM v1.31.2 · MySQL 8 / SQLite · gormigrate v2 · ULID · testify.

**Spec:** `docs/superpowers/specs/2026-12-09-octopus-v2-p0-design.md`

## Global Constraints

- Module `github.com/yi-nology/octopus-v2`；不 import v1 `github.com/yi-nology/octopus/...`。
- MySQL 8 生产、SQLite 测试；同一套 gormigrate migration。
- 所有 `{id}` 是 `public_id`（ULID）；内部主键 `BIGINT UNSIGNED`。
- HTTP 响应固定包络 `{"data":...,"error":...,"request_id":"..."}`；错误统一 `kernel/errors`。
- 模块间只 import 对方 `port`；`platform` 不 import `modules`。
- 禁止全局 repository、包级业务单例、裸 `go func`（用 `oekit/concurrency/async`）。
- 凭据按 manifest `secret_fields` 拆分加密；API 响应掩码。
- 每个 task 结束 `go test ./...` 通过并 commit。

---

## File Map

| 路径 | 责任 |
|---|---|
| `cmd/octopusd/main.go` | 组合根 |
| `cmd/octopus-migrate/main.go` | 迁移入口 |
| `internal/platform/config` | strict YAML + defaults |
| `internal/platform/logging` | logx |
| `internal/platform/database` | gormx、TxManager、gormigrate |
| `internal/platform/httpserver` | Hertz、request id、响应包络 |
| `internal/platform/auth` | X-Auth-* 身份 |
| `internal/kernel/{errors,id,clock,pagination,transaction}` | 共享原语 |
| `internal/testkit` | SQLite/clock/id 夹具 |
| `pkg/botplugin` | Manifest/ConfigField/Message 契约 |
| `internal/modules/channel` | Channel 领域/仓储/应用/HTTP/静态 catalog |
| `internal/modules/template` | Template 领域/仓储/应用/渲染器/HTTP |
| `internal/modules/delivery` | SendJob/Attempt/outbox/应用/HTTP |
| `migrations` | migration 汇总 |
| `api/openapi` | OpenAPI |
| `tests/e2e` | 端到端 |

---

### Task 1: Bootstrap + config + CI

**Files:** `go.mod`, `internal/platform/config/{config.go,config_test.go}`, `cmd/octopusd/main.go`, `etc/config-local.yaml`, `Makefile`, `.gitignore`, `.github/workflows/ci.yml`.

**Interfaces:** `config.Load(path string) (*Config, error)`；`Config{Server,Database,Auth,Encryption,Bots,Outbox,Telemetry}`。

- [ ] **Step 1: Init module and dependencies**

```bash
cd /Users/zhangyi/my_project/octopus-v2
go mod init github.com/yi-nology/octopus-v2
go get github.com/cloudwego/hertz@v0.10.6 github.com/oekit/hertz@v0.19.2
go get github.com/oekit/core@v0.22.0 github.com/oekit/logx@v0.15.0
go get github.com/oekit/metrics@v0.4.3 github.com/oekit/tracing@v0.5.1
go get github.com/oekit/middleware@v0.29.0 github.com/oekit/gormx@v0.16.2
go get github.com/oekit/pkg@v0.73.0 github.com/oekit/concurrency@v0.44.0
go get gorm.io/gorm@v1.31.2 gorm.io/driver/mysql@v1.6.0 github.com/glebarez/sqlite@v1.11.0
go get github.com/go-gormigrate/gormigrate/v2@v2.1.5 github.com/oklog/ulid/v2@v2.1.1
go get github.com/tetratelabs/wazero@v1.12.0 github.com/stretchr/testify@v1.12.1
```

- [ ] **Step 2: Write failing config test**

`internal/platform/config/config_test.go`:
```go
package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLoadDefaultsAndStrict(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte(`
server: {addr: ":8080"}
database: {driver: sqlite, dsn: "file:test.db"}
encryption: {key: "test-key"}
`), 0o600))
	cfg, err := Load(path)
	require.NoError(t, err)
	require.Equal(t, 30, cfg.Server.ReadTimeoutSec)
	require.Equal(t, 4, cfg.Bots.MaxInstances)
	require.Equal(t, 20, cfg.Outbox.BatchSize)

	require.NoError(t, os.WriteFile(path, []byte("nosuchkey: 1\n"), 0o600))
	_, err = Load(path)
	require.Error(t, err)
	require.Contains(t, err.Error(), "nosuchkey")
}
```

- [ ] **Step 3: Run failing test**

`go test ./internal/platform/config -v` → FAIL `undefined: Load`.

- [ ] **Step 4: Implement config**

`internal/platform/config/config.go`:
```go
package config

import (
	"time"

	oekitconfig "github.com/oekit/core/config"
)

type Config struct {
	Server     ServerConfig     `yaml:"server"`
	Database   DatabaseConfig   `yaml:"database"`
	Auth       AuthConfig       `yaml:"auth"`
	Encryption EncryptionConfig `yaml:"encryption"`
	Bots       BotsConfig       `yaml:"bots"`
	Outbox     OutboxConfig     `yaml:"outbox"`
	Telemetry  TelemetryConfig  `yaml:"telemetry"`
}

type ServerConfig struct {
	Addr            string `yaml:"addr"`
	ReadTimeoutSec  int    `yaml:"read_timeout_sec"`
	WriteTimeoutSec int    `yaml:"write_timeout_sec"`
}

type DatabaseConfig struct {
	Driver       string `yaml:"driver"`
	DSN          string `yaml:"dsn"`
	MaxOpenConns int    `yaml:"max_open_conns"`
	MaxIdleConns int    `yaml:"max_idle_conns"`
}

type AuthConfig struct {
	DevUserID    string   `yaml:"dev_user_id"`
	AdminRoleIDs []string `yaml:"admin_role_ids"`
}

type EncryptionConfig struct {
	Key     string   `yaml:"key"`
	OldKeys []string `yaml:"old_keys"`
}

type BotsConfig struct {
	Dir          string        `yaml:"dir"`
	MaxInstances int           `yaml:"max_instances"`
	MemoryPages  uint32        `yaml:"memory_pages"`
	CallTimeout  time.Duration `yaml:"call_timeout"`
}

type OutboxConfig struct {
	Interval    time.Duration `yaml:"interval"`
	BatchSize   int           `yaml:"batch_size"`
	MaxAttempts int           `yaml:"max_attempts"`
	StaleAfter  time.Duration `yaml:"stale_after"`
}

type TelemetryConfig struct {
	MetricsAddr    string `yaml:"metrics_addr"`
	TracingEnabled bool   `yaml:"tracing_enabled"`
}

func Load(path string) (*Config, error) {
	var cfg Config
	if err := oekitconfig.LoadFile(path, &cfg, oekitconfig.WithStrict()); err != nil {
		return nil, err
	}
	cfg.applyDefaults()
	return &cfg, nil
}

func (c *Config) applyDefaults() {
	if c.Server.Addr == "" { c.Server.Addr = ":8080" }
	if c.Server.ReadTimeoutSec == 0 { c.Server.ReadTimeoutSec = 30 }
	if c.Server.WriteTimeoutSec == 0 { c.Server.WriteTimeoutSec = 30 }
	if c.Database.MaxOpenConns == 0 { c.Database.MaxOpenConns = 50 }
	if c.Database.MaxIdleConns == 0 { c.Database.MaxIdleConns = 10 }
	// DevUserID 无默认值：生产必须由网关注入 X-Auth-*；只有 config-local 显式配置 dev_user_id。
	if c.Bots.Dir == "" { c.Bots.Dir = "./plugins/bots" }
	if c.Bots.MaxInstances == 0 { c.Bots.MaxInstances = 4 }
	if c.Bots.MemoryPages == 0 { c.Bots.MemoryPages = 512 }
	if c.Bots.CallTimeout == 0 { c.Bots.CallTimeout = 30 * time.Second }
	if c.Outbox.Interval == 0 { c.Outbox.Interval = time.Second }
	if c.Outbox.BatchSize == 0 { c.Outbox.BatchSize = 20 }
	if c.Outbox.MaxAttempts == 0 { c.Outbox.MaxAttempts = 5 }
	if c.Outbox.StaleAfter == 0 { c.Outbox.StaleAfter = 5 * time.Minute }
	if c.Telemetry.MetricsAddr == "" { c.Telemetry.MetricsAddr = ":9090" }
}
```

- [ ] **Step 5: Add main/YAML/Makefile/ignore/CI**

`cmd/octopusd/main.go`:
```go
package main

import (
	"flag"
	"log"

	"github.com/yi-nology/octopus-v2/internal/platform/config"
)

func main() {
	path := flag.String("config", "etc/config-local.yaml", "config file")
	flag.Parse()
	if _, err := config.Load(*path); err != nil {
		log.Fatalf("load config: %v", err)
	}
	log.Println("octopus-v2 bootstrap ok")
}
```

`etc/config-local.yaml`:
```yaml
server: {addr: ":8080"}
database:
  driver: sqlite
  dsn: "file:data/octopus.db?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
  max_open_conns: 1
  max_idle_conns: 1
auth: {dev_user_id: "dev-user", admin_role_ids: ["1"]}
encryption: {key: "${OCTOPUS_ENCRYPTION_KEY:octopus-v2-local-dev-key}"}
bots: {dir: "./plugins/bots", max_instances: 4, memory_pages: 512, call_timeout: 30s}
outbox: {interval: 1s, batch_size: 20, max_attempts: 5, stale_after: 5m}
telemetry: {metrics_addr: ":9090"}
```

`Makefile`:
```make
.PHONY: build test test-race lint run migrate clean
build:
	go build -o bin/octopusd ./cmd/octopusd
	go build -o bin/octopus-migrate ./cmd/octopus-migrate
test:
	go test ./...
test-race:
	go test -race ./...
lint:
	go vet ./...
	staticcheck ./...
	govulncheck ./...
run: build
	mkdir -p data
	./bin/octopusd -config etc/config-local.yaml
migrate: build
	./bin/octopus-migrate -config etc/config-local.yaml
clean:
	rm -rf bin data
```

`.gitignore`:
```gitignore
bin/
data/
*.db
*.db-*
.env
.env.*
.DS_Store
```

`.github/workflows/ci.yml`:
```yaml
name: ci
on: [push, pull_request]
permissions: {contents: read}
jobs:
  test:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
      - uses: actions/setup-go@v7
        with: {go-version-file: go.mod, cache: true}
      - run: go vet ./...
      - run: go test -race ./...
  lint:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
      - uses: actions/setup-go@v7
        with: {go-version-file: go.mod, cache: true}
      - run: go run honnef.co/go/tools/cmd/staticcheck@2026.2.2 ./...
      - run: go run golang.org/x/vuln/cmd/govulncheck@v1.7.0 ./...
  secrets:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
        with: {fetch-depth: 0}
      - run: |
          curl -sSfL https://github.com/gitleaks/gitleaks/releases/download/v8.30.1/gitleaks_8.30.1_linux_x64.tar.gz -o /tmp/gitleaks.tgz
          tar -xzf /tmp/gitleaks.tgz -C /tmp gitleaks
          /tmp/gitleaks detect --source . --log-opts=--all --redact -v --no-banner
```

- [ ] **Step 6: Verify and commit**

`go test ./internal/platform/config -v && go build ./...`
```bash
git add . && git commit -m "feat: bootstrap octopus-v2 module, config and CI"
```

---

### Task 2: Kernel primitives

**Files:** `internal/kernel/errors/{errors.go,errors_test.go}`, `internal/kernel/id/id.go`, `internal/kernel/clock/clock.go`, `internal/kernel/pagination/pagination.go`, `internal/kernel/transaction/transaction.go`.

**Interfaces:** `kerrors.Code/New/Wrap/CodeOf/HTTPStatus`；`id.Generator/NewULID`；`clock.Clock/System`；`pagination.Page/Result[T]`；`transaction.Manager/WithTx/TxFrom`。

- [ ] **Step 1: Write failing error test**

`internal/kernel/errors/errors_test.go`:
```go
package kerrors

import (
	stderrors "errors"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWrapAndHTTPStatus(t *testing.T) {
	base := stderrors.New("db down")
	err := Wrap(CodeInternal, "query failed", base)
	require.Equal(t, 500, HTTPStatus(CodeOf(err)))
	require.True(t, stderrors.Is(err, base))
	require.Equal(t, CodeInternal, CodeOf(stderrors.New("x")))
}
```

- [ ] **Step 2: Implement errors**

`internal/kernel/errors/errors.go`:
```go
package kerrors

import stderrors "errors"

type Code string

const (
	CodeInvalidArgument         Code = "invalid_argument"
	CodeUnauthenticated         Code = "unauthenticated"
	CodePermissionDenied        Code = "permission_denied"
	CodeNotFound                Code = "not_found"
	CodeConflict                Code = "conflict"
	CodeInternal                Code = "internal"
	CodeRateLimited             Code = "rate_limited"
	CodeChannelNotFound         Code = "channel_not_found"
	CodeChannelNameConflict     Code = "channel_name_conflict"
	CodeChannelTypeUnknown      Code = "channel_type_unknown"
	CodeChannelConfigInvalid    Code = "channel_config_invalid"
	CodeCredentialDecryptFailed Code = "credential_decrypt_failed"
	CodeTemplateNotFound        Code = "template_not_found"
	CodeTemplateNameConflict    Code = "template_name_conflict"
	CodeTemplateRenderFailed    Code = "template_render_failed"
	CodeSendJobNotFound         Code = "send_job_not_found"
	CodeChannelDisabled         Code = "channel_disabled"
	CodeIdempotencyConflict     Code = "idempotency_conflict"
)

type Error struct {
	Code    Code           `json:"code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details,omitempty"`
	cause   error
}

func New(code Code, msg string) *Error { return &Error{Code: code, Message: msg} }
func Wrap(code Code, msg string, cause error) *Error {
	return &Error{Code: code, Message: msg, cause: cause}
}
func (e *Error) Error() string { return e.Message }
func (e *Error) Unwrap() error { return e.cause }

func CodeOf(err error) Code {
	var e *Error
	if stderrors.As(err, &e) {
		return e.Code
	}
	return CodeInternal
}

func HTTPStatus(code Code) int {
	switch code {
	case CodeInvalidArgument, CodeChannelConfigInvalid, CodeChannelTypeUnknown, CodeChannelDisabled, CodeTemplateRenderFailed:
		return 400
	case CodeUnauthenticated:
		return 401
	case CodePermissionDenied:
		return 403
	case CodeNotFound, CodeChannelNotFound, CodeTemplateNotFound, CodeSendJobNotFound:
		return 404
	case CodeConflict, CodeChannelNameConflict, CodeTemplateNameConflict, CodeIdempotencyConflict:
		return 409
	case CodeRateLimited:
		return 429
	default:
		return 500
	}
}
```

- [ ] **Step 3: Implement id/clock/pagination/transaction**

`id.go`:
```go
package id

import "github.com/oklog/ulid/v2"

type Generator interface{ New() string }
type ULID struct{}
func NewULID() *ULID                 { return &ULID{} }
func (*ULID) New() string            { return ulid.Make().String() }
```

`clock.go`:
```go
package clock

import "time"

type Clock interface{ Now() time.Time }
type System struct{}
func (System) Now() time.Time { return time.Now().UTC() }
```

`pagination.go`:
```go
package pagination

type Page struct{ Page, Size int }

func New(page, size int) Page {
	if page < 1 { page = 1 }
	if size < 1 { size = 20 }
	if size > 200 { size = 200 }
	return Page{Page: page, Size: size}
}
func (p Page) Offset() int { return (p.Page - 1) * p.Size }

type Result[T any] struct {
	Items      []T  `json:"items"`
	Pagination Meta `json:"pagination"`
}

type Meta struct {
	Page     int   `json:"page"`
	PageSize int   `json:"page_size"`
	Total    int64 `json:"total"`
}
```

`transaction.go`:
```go
package transaction

import "context"

type Manager interface {
	Within(ctx context.Context, fn func(ctx context.Context) error) error
}

type txKey struct{}
func WithTx(ctx context.Context, tx any) context.Context { return context.WithValue(ctx, txKey{}, tx) }
func TxFrom(ctx context.Context) (any, bool) {
	v, ok := ctx.Value(txKey{}).(any)
	return v, ok
}
```

- [ ] **Step 4: Test and commit**

`go test ./internal/kernel/...`
```bash
git add internal/kernel && git commit -m "feat(kernel): errors, id, clock, pagination, tx context"
```

---

### Task 3: Database platform + testkit

**Files:** `internal/platform/database/{db.go,tx.go,migrate.go,db_test.go}`, `internal/testkit/db.go`.

**Interfaces:** `database.Open(config.DatabaseConfig) (*gorm.DB, error)`；`database.NewTxManager(*gorm.DB) *TxManager`；`database.Migrate(*gorm.DB, []*gormigrate.Migration) error`；`testkit.NewSQLite(t) *gorm.DB`。

- [ ] **Step 1: Write DB test**

```go
package database

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yi-nology/octopus-v2/internal/kernel/transaction"
	"github.com/yi-nology/octopus-v2/internal/platform/config"
)

func TestOpenSQLiteAndTx(t *testing.T) {
	db, err := Open(config.DatabaseConfig{Driver: "sqlite", DSN: "file:testdb?mode=memory&cache=shared&_pragma=busy_timeout(5000)"})
	require.NoError(t, err)
	require.NoError(t, db.Exec("CREATE TABLE t (id INTEGER PRIMARY KEY, v TEXT)").Error)
	tm := NewTxManager(db)
	require.NoError(t, tm.Within(context.Background(), func(ctx context.Context) error {
		_, ok := transaction.TxFrom(ctx)
		require.True(t, ok)
		return db.WithContext(ctx).Exec("INSERT INTO t(v) VALUES ('x')").Error
	}))
	var n int64
	require.NoError(t, db.Table("t").Count(&n).Error)
	require.Equal(t, int64(1), n)
}
```

- [ ] **Step 2: Implement DB/tx/migrate**

`db.go`:
```go
package database

import (
	"fmt"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/oekit/gormx"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"

	"github.com/yi-nology/octopus-v2/internal/platform/config"
)

func Open(cfg config.DatabaseConfig) (*gorm.DB, error) {
	var d gorm.Dialector
	switch cfg.Driver {
	case "mysql":
		d = mysql.Open(cfg.DSN)
	case "sqlite", "":
		d = sqlite.Open(cfg.DSN)
	default:
		return nil, fmt.Errorf("unsupported database driver %q", cfg.Driver)
	}
	return gormx.Open(d,
		gormx.WithConnectionPool(cfg.MaxOpenConns, cfg.MaxIdleConns, time.Hour),
		gormx.WithGormOptions(&gorm.Config{TranslateError: true}),
	)
}
```

`tx.go`:
```go
package database

import (
	"context"

	"github.com/yi-nology/octopus-v2/internal/kernel/transaction"
	"gorm.io/gorm"
)

type TxManager struct{ db *gorm.DB }
func NewTxManager(db *gorm.DB) *TxManager { return &TxManager{db: db} }
func (m *TxManager) Within(ctx context.Context, fn func(context.Context) error) error {
	return m.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(transaction.WithTx(ctx, tx))
	})
}
```

`migrate.go`:
```go
package database

import (
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

func Migrate(db *gorm.DB, ms []*gormigrate.Migration) error {
	return gormigrate.New(db, gormigrate.DefaultOptions, ms).Migrate()
}
```

- [ ] **Step 3: Implement testkit**

`internal/testkit/db.go`:
```go
package testkit

import (
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/oekit/gormx"
	"gorm.io/gorm"
)

func NewSQLite(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "test.db") + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
	db, err := gormx.Open(sqlite.Open(dsn), gormx.WithGormOptions(&gorm.Config{TranslateError: true}))
	if err != nil { t.Fatalf("open sqlite: %v", err) }
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db
}
```

- [ ] **Step 4: Test and commit**

`go test ./internal/platform/database -v`
```bash
git add internal/platform/database internal/testkit
git commit -m "feat(platform): database, tx manager, migration runner, sqlite testkit"
```

---

### Task 4: HTTP server, envelope, auth

**Files:** `internal/platform/httpserver/{server.go,response.go,requestid.go,response_test.go}`, `internal/platform/auth/{auth.go,auth_test.go}`.

**Interfaces:** `httpserver.New(config.ServerConfig) *server.Hertz`；`httpserver.OK/Fail/Created/Accepted`；`auth.Middleware(config.AuthConfig) app.HandlerFunc`；`auth.From(*app.RequestContext) Identity`。

- [ ] **Step 1: Write auth test**

```go
package auth

import (
	"testing"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/test/assert"
	"github.com/yi-nology/octopus-v2/internal/platform/config"
)

func TestGatewayHeadersAndAdmin(t *testing.T) {
	c := app.NewContext(0)
	c.Request.Header.Set("X-Auth-User-Id", "u1")
	c.Request.Header.Set("X-Auth-Username", "alice")
	c.Request.Header.Set("X-Auth-Role-Ids", "2,1")
	Middleware(config.AuthConfig{AdminRoleIDs: []string{"1"}})(nil, c)
	id := From(c)
	assert.DeepEqual(t, "u1", id.UserID)
	assert.True(t, id.IsAdmin)
}

func TestDevFallback(t *testing.T) {
	c := app.NewContext(0)
	Middleware(config.AuthConfig{DevUserID: "dev"})(nil, c)
	assert.DeepEqual(t, "dev", From(c).UserID)
}

func TestMissingIdentityRejected(t *testing.T) {
	c := app.NewContext(0)
	Middleware(config.AuthConfig{})(nil, c)
	assert.DeepEqual(t, 401, c.Response.StatusCode())
}
```

- [ ] **Step 2: Implement auth**

```go
package auth

import (
	"context"
	"strings"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/yi-nology/octopus-v2/internal/platform/config"
)

type Identity struct {
	UserID, Username string
	Roles            []string
	IsAdmin          bool
}

const key = "octopus.identity"

func Middleware(cfg config.AuthConfig) app.HandlerFunc {
	admins := map[string]bool{}
	for _, r := range cfg.AdminRoleIDs { admins[r] = true }
	return func(ctx context.Context, c *app.RequestContext) {
		path := string(c.Request.URI().Path())
		if path == "/healthz" || path == "/readyz" || path == "/metrics" {
			c.Next(ctx)
			return
		}
		uid := string(c.Request.Header.Peek("X-Auth-User-Id"))
		if uid == "" { uid = cfg.DevUserID }
		if uid == "" {
			reqID, _ := c.Get("request_id")
			c.AbortWithStatusJSON(401, map[string]any{
				"data": nil,
				"error": map[string]string{"code": "unauthenticated", "message": "missing identity"},
				"request_id": reqID,
			})
			return
		}
		roles := strings.Split(string(c.Request.Header.Peek("X-Auth-Role-Ids")), ",")
		isAdmin := false
		for _, r := range roles {
			if admins[strings.TrimSpace(r)] { isAdmin = true; break }
		}
		c.Set(key, Identity{
			UserID: uid,
			Username: string(c.Request.Header.Peek("X-Auth-Username")),
			Roles: roles, IsAdmin: isAdmin,
		})
		c.Next(ctx)
	}
}

func From(c *app.RequestContext) Identity {
	v, ok := c.Get(key)
	if !ok { return Identity{} }
	return v.(Identity)
}
```

- [ ] **Step 3: Implement response/request id/server**

`response.go`:
```go
package httpserver

import (
	stderrors "errors"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/yi-nology/octopus-v2/internal/kernel/errors"
)

type envelope struct {
	Data      any        `json:"data"`
	Error     *errorBody `json:"error"`
	RequestID string     `json:"request_id"`
}
type errorBody struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details,omitempty"`
}

func OK(c *app.RequestContext, data any)      { c.JSON(200, envelope{Data: data, RequestID: requestID(c)}) }
func Created(c *app.RequestContext, data any) { c.JSON(201, envelope{Data: data, RequestID: requestID(c)}) }
func Accepted(c *app.RequestContext, data any) { c.JSON(202, envelope{Data: data, RequestID: requestID(c)}) }
func Fail(c *app.RequestContext, err error) {
	var e *kerrors.Error
	if !stderrors.As(err, &e) {
		e = kerrors.New(kerrors.CodeInternal, "internal error")
	}
	c.JSON(kerrors.HTTPStatus(e.Code), envelope{
		Error: &errorBody{Code: string(e.Code), Message: e.Message, Details: e.Details},
		RequestID: requestID(c),
	})
}
func requestID(c *app.RequestContext) string {
	if v, ok := c.Get("request_id"); ok { return v.(string) }
	return ""
}
```

`requestid.go`:
```go
package httpserver

import (
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/oklog/ulid/v2"
)

func RequestID() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		id := string(c.Request.Header.Peek("X-Request-Id"))
		if id == "" { id = ulid.Make().String() }
		c.Set("request_id", id)
		c.Response.Header.Set("X-Request-Id", id)
		c.Next(ctx)
	}
}
```

`server.go`:
```go
package httpserver

import (
	"time"

	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/yi-nology/octopus-v2/internal/platform/config"
)

func New(cfg config.ServerConfig) *server.Hertz {
	h := server.Default(
		server.WithHostPorts(cfg.Addr),
		server.WithReadTimeout(time.Duration(cfg.ReadTimeoutSec)*time.Second),
		server.WithWriteTimeout(time.Duration(cfg.WriteTimeoutSec)*time.Second),
	)
	h.Use(RequestID())
	return h
}
```

- [ ] **Step 4: Test and commit**

`go test ./internal/platform/auth ./internal/platform/httpserver -v`
```bash
git add internal/platform/auth internal/platform/httpserver
git commit -m "feat(platform): hertz server, envelope, request id, gateway auth"
```

---

### Task 5: bot manifest contract + channel domain + cipher

**Files:** `pkg/botplugin/{types.go,types_test.go}`, `internal/modules/channel/domain/{channel.go,errors.go,channel_test.go}`, `internal/modules/channel/port/ports.go`, `internal/modules/channel/adapter/secretx/{cipher.go,cipher_test.go}`.

**Interfaces:** `botplugin.Manifest/ConfigField/Capabilities/Message/SendResult/PluginError`；`Manifest.Validate/ValidateConfig/IsSecret`；`domain.Channel/NewChannel/Update/Archive`；`port.Repository/Cipher/BotCatalog/Snapshot/Reader/ListFilter`；`secretx.NewCipher`。

- [ ] **Step 1: Write manifest test**

```go
package botplugin

import (
	"testing"
	"github.com/stretchr/testify/require"
)

func TestManifestValidateAndConfig(t *testing.T) {
	m := Manifest{APIVersion: APIV1, ABIVersion: 1, Name: "webhook",
		Capabilities: Capabilities{Send: true, Network: []string{"public"}},
		Config: []ConfigField{{Key: "url", Type: "string", Required: true}, {Key: "secret", Type: "password"}},
		SecretFields: []string{"secret"}}
	require.NoError(t, m.Validate())
	require.Error(t, m.ValidateConfig(map[string]any{}))
	require.NoError(t, m.ValidateConfig(map[string]any{"url": "https://example.com"}))
}
```

- [ ] **Step 2: Implement botplugin types**

`pkg/botplugin/types.go`:
```go
package botplugin

import (
	"encoding/json"
	"fmt"
	"regexp"
	"time"
)

type APIVersion string
const APIV1 APIVersion = "botplugin/v1"

type Capabilities struct {
	Send    bool     `json:"send"`
	Receive bool     `json:"receive"`
	Stream  bool     `json:"stream"`
	Card    bool     `json:"card"`
	Media   bool     `json:"media"`
	Network []string `json:"network,omitempty"`
}
type ConfigField struct {
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	Type     string   `json:"type"`
	Required bool     `json:"required,omitempty"`
	Default  any      `json:"default,omitempty"`
	Options  []string `json:"options,omitempty"`
	Help     string   `json:"help,omitempty"`
}
type Manifest struct {
	APIVersion   APIVersion   `json:"api_version"`
	ABIVersion   int          `json:"abi_version"`
	Name         string       `json:"name"`
	DisplayName  string       `json:"display_name"`
	Version      string       `json:"version"`
	Description  string       `json:"description"`
	Capabilities Capabilities `json:"capabilities"`
	Config       []ConfigField `json:"config"`
	SecretFields []string     `json:"secret_fields"`
}

var nameRE = regexp.MustCompile(`^[a-z][a-z0-9_]{1,31}$`)

func (m Manifest) Validate() error {
	if m.APIVersion != APIV1 { return fmt.Errorf("unsupported api_version %q", m.APIVersion) }
	if m.ABIVersion != 1 { return fmt.Errorf("unsupported abi_version %d", m.ABIVersion) }
	if !nameRE.MatchString(m.Name) { return fmt.Errorf("invalid bot name %q", m.Name) }
	if !m.Capabilities.Send { return fmt.Errorf("bot %s must support send", m.Name) }
	keys := map[string]bool{}
	for _, f := range m.Config {
		if f.Key == "" { return fmt.Errorf("empty config key") }
		if keys[f.Key] { return fmt.Errorf("duplicate config key %q", f.Key) }
		switch f.Type {
		case "string", "password", "number", "boolean", "select", "json":
		default:
			return fmt.Errorf("config field %q has unsupported type %q", f.Key, f.Type)
		}
		keys[f.Key] = true
	}
	for _, s := range m.SecretFields {
		if !keys[s] { return fmt.Errorf("secret field %q not in config", s) }
	}
	return nil
}

func (m Manifest) ValidateConfig(cfg map[string]any) error {
	for _, f := range m.Config {
		v, ok := cfg[f.Key]
		if !ok || v == nil || v == "" {
			if f.Required { return fmt.Errorf("%s is required", f.Key) }
			continue
		}
		switch f.Type {
		case "string", "password":
			if _, ok := v.(string); !ok { return fmt.Errorf("%s must be string", f.Key) }
		case "number":
			switch v.(type) {
			case float64, int, int64, json.Number:
			default:
				return fmt.Errorf("%s must be number", f.Key)
			}
		case "boolean":
			if _, ok := v.(bool); !ok { return fmt.Errorf("%s must be boolean", f.Key) }
		case "select":
			s, ok := v.(string)
			if !ok { return fmt.Errorf("%s must be string", f.Key) }
			found := false
			for _, o := range f.Options { if o == s { found = true } }
			if !found { return fmt.Errorf("%s must be one of %v", f.Key, f.Options) }
		case "json":
			switch v.(type) {
			case map[string]any, []any, string:
			default:
				return fmt.Errorf("%s must be a JSON object, array or string", f.Key)
			}
		}
	}
	return nil
}
func (m Manifest) IsSecret(key string) bool {
	for _, s := range m.SecretFields { if s == key { return true } }
	return false
}

type Message struct {
	Content  string         `json:"content"`
	Format   string         `json:"format,omitempty"`
	Metadata map[string]any `json:"metadata,omitempty"`
}
type SendResult struct {
	StatusCode   int           `json:"status_code"`
	Body         string        `json:"body,omitempty"`
	RetryAfter   time.Duration `json:"-"`
	RetryAfterMS int64         `json:"retry_after_ms,omitempty"`
}
type PluginError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}
```

- [ ] **Step 3: Implement channel domain/ports/cipher**

`domain/errors.go`:
```go
package domain

import kerrors "github.com/yi-nology/octopus-v2/internal/kernel/errors"

var (
	ErrNotFound      = kerrors.New(kerrors.CodeChannelNotFound, "channel not found")
	ErrNameConflict  = kerrors.New(kerrors.CodeChannelNameConflict, "channel name already exists")
	ErrTypeUnknown   = kerrors.New(kerrors.CodeChannelTypeUnknown, "unknown channel type")
	ErrConfigInvalid = kerrors.New(kerrors.CodeChannelConfigInvalid, "invalid channel config")
	ErrDisabled      = kerrors.New(kerrors.CodeChannelDisabled, "channel is disabled")
)
```

`domain/channel.go`:
```go
package domain

import "time"

type Status string
const (
	StatusEnabled  Status = "enabled"
	StatusDisabled Status = "disabled"
	StatusArchived Status = "archived"
)
type Channel struct {
	ID                   uint64
	PublicID, OwnerID    string
	Name, Type           string
	Status               Status
	Config               map[string]any
	CreatedAt, UpdatedAt time.Time
}
type Credential struct {
	ChannelID  uint64
	Ciphertext []byte
	KeyVersion string
}

func NewChannel(publicID, ownerID, name, typ string, cfg map[string]any, now time.Time) (*Channel, error) {
	if name == "" || typ == "" { return nil, ErrConfigInvalid }
	return &Channel{
		PublicID: publicID, OwnerID: ownerID, Name: name, Type: typ,
		Status: StatusEnabled, Config: cfg, CreatedAt: now, UpdatedAt: now,
	}, nil
}
func (c *Channel) Update(name string, cfg map[string]any, now time.Time) error {
	if c.Status == StatusArchived { return ErrDisabled }
	if name == "" { return ErrConfigInvalid }
	c.Name, c.Config, c.UpdatedAt = name, cfg, now
	return nil
}
func (c *Channel) Archive(now time.Time) {
	c.Status, c.UpdatedAt = StatusArchived, now
}
```

`port/ports.go`:
```go
package port

import (
	"context"

	"github.com/yi-nology/octopus-v2/internal/modules/channel/domain"
	"github.com/yi-nology/octopus-v2/pkg/botplugin"
)

type ListFilter struct {
	OwnerID string
	All     bool
	Type    string
	Status  string
	Page    int
	PageSize int
}
type Repository interface {
	Create(ctx context.Context, ch *domain.Channel, cred *domain.Credential) error
	Update(ctx context.Context, ch *domain.Channel, cred *domain.Credential) error
	GetByID(ctx context.Context, id uint64) (*domain.Channel, error)
	GetByPublicID(ctx context.Context, ownerID, publicID string) (*domain.Channel, error)
	List(ctx context.Context, f ListFilter) ([]*domain.Channel, int64, error)
	Archive(ctx context.Context, ownerID, publicID string) error
	GetCredential(ctx context.Context, channelID uint64) (*domain.Credential, error)
}
type Cipher interface {
	Encrypt([]byte) ([]byte, string, error)
	Decrypt([]byte, string) ([]byte, error)
}
type BotCatalog interface {
	List() []botplugin.Manifest
	Get(name string) (botplugin.Manifest, bool)
	Validate(ctx context.Context, name string, config map[string]any) error
}
type Snapshot struct {
	ID       uint64
	PublicID string
	OwnerID  string
	Type     string
	Status   string
	Config   map[string]any
	Secret   map[string]any
}
type Reader interface {
	GetSnapshot(ctx context.Context, ownerID, publicID string) (*Snapshot, error)
	GetSnapshotByID(ctx context.Context, channelID uint64) (*Snapshot, error)
}
```

`adapter/secretx/cipher.go`:
```go
package secretx

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	oekitsecretx "github.com/oekit/pkg/secretx"
)

type Cipher struct {
	ring    *oekitsecretx.KeyRing
	version string
}
func NewCipher(primary string, old []string) (*Cipher, error) {
	if primary == "" { return nil, fmt.Errorf("encryption key is required") }
	olds := make([][]byte, 0, len(old))
	for _, k := range old {
		if k != "" { olds = append(olds, derive(k)) }
	}
	ring, err := oekitsecretx.NewKeyRing(derive(primary), olds...)
	if err != nil { return nil, err }
	sum := sha256.Sum256([]byte(primary))
	return &Cipher{ring: ring, version: hex.EncodeToString(sum[:4])}, nil
}
func derive(s string) []byte { b := make([]byte, 32); copy(b, []byte(s)); return b }
func (c *Cipher) Encrypt(pt []byte) ([]byte, string, error) {
	if len(pt) == 0 { return nil, c.version, nil }
	ct, err := c.ring.Seal(pt)
	if err != nil { return nil, "", err }
	return []byte(ct), c.version, nil
}
func (c *Cipher) Decrypt(ct []byte, _ string) ([]byte, error) {
	if len(ct) == 0 { return nil, nil }
	pt, err := c.ring.Open(string(ct))
	if err != nil { return nil, err }
	return []byte(pt), nil
}
```

- [ ] **Step 4: Test and commit**

`go test ./pkg/botplugin ./internal/modules/channel/...`
```bash
git add pkg/botplugin internal/modules/channel
git commit -m "feat(channel): bot manifest contract, domain, ports, secretx cipher"
```

---

### Task 6: Channel repository

**Files:** `internal/modules/channel/adapter/mysql/{model.go,migrations.go,repo.go,repo_test.go}`.

**Interfaces:** `mysql.NewRepository(*gorm.DB) *Repository`；`mysql.Migrations() []*gormigrate.Migration`；implements `port.Repository`。

- [ ] **Step 1: Write repo test**

```go
package mysql

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yi-nology/octopus-v2/internal/modules/channel/domain"
	"github.com/yi-nology/octopus-v2/internal/platform/database"
	"github.com/yi-nology/octopus-v2/internal/testkit"
)

func TestRepoCreateGetScope(t *testing.T) {
	db := testkit.NewSQLite(t)
	require.NoError(t, database.Migrate(db, Migrations()))
	repo := NewRepository(db)
	now := time.Now().UTC()
	ch := &domain.Channel{PublicID: "01JTEST", OwnerID: "u1", Name: "ch", Type: "webhook", Status: domain.StatusEnabled, Config: map[string]any{"url": "https://x"}, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, repo.Create(context.Background(), ch, &domain.Credential{Ciphertext: []byte("ct"), KeyVersion: "v1"}))
	got, err := repo.GetByPublicID(context.Background(), "u1", "01JTEST")
	require.NoError(t, err)
	require.Equal(t, "ch", got.Name)
	_, err = repo.GetByPublicID(context.Background(), "u2", "01JTEST")
	require.ErrorIs(t, err, domain.ErrNotFound)
}
```

- [ ] **Step 2: Implement model + migration**

`model.go`:
```go
package mysql

import (
	"time"

	"gorm.io/datatypes"
)

type ChannelModel struct {
	ID         uint64         `gorm:"primaryKey;autoIncrement"`
	PublicID   string         `gorm:"type:char(26);not null;uniqueIndex:uk_channel_public_id"`
	OwnerID    string         `gorm:"type:varchar(64);not null;uniqueIndex:uk_channel_owner_name,priority:1;index:idx_channel_owner_type_status,priority:1"`
	Name       string         `gorm:"type:varchar(128);not null;uniqueIndex:uk_channel_owner_name,priority:2"`
	Type       string         `gorm:"type:varchar(32);not null;index:idx_channel_owner_type_status,priority:2"`
	Status     string         `gorm:"type:varchar(16);not null;index:idx_channel_owner_type_status,priority:3"`
	ConfigJSON datatypes.JSON `gorm:"type:json;not null"`
	CreatedAt  time.Time      `gorm:"type:datetime(3);not null;index:idx_channel_created_at"`
	UpdatedAt  time.Time      `gorm:"type:datetime(3);not null"`
}
func (ChannelModel) TableName() string { return "channels" }

type CredentialModel struct {
	ChannelID  uint64    `gorm:"primaryKey"`
	Ciphertext []byte    `gorm:"type:mediumblob;not null"`
	KeyVersion string    `gorm:"type:varchar(32);not null"`
	UpdatedAt  time.Time `gorm:"type:datetime(3);not null"`
}
func (CredentialModel) TableName() string { return "channel_credentials" }
```

`migrations.go`:
```go
package mysql

import (
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

func Migrations() []*gormigrate.Migration {
	return []*gormigrate.Migration{{
		ID: "20261209_01_channel",
		Migrate: func(tx *gorm.DB) error {
			return tx.AutoMigrate(&ChannelModel{}, &CredentialModel{})
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Migrator().DropTable("channel_credentials", "channels")
		},
	}}
}
```

- [ ] **Step 3: Implement repo**

`repo.go` core:
```go
package mysql

import (
	"context"
	"encoding/json"
	"errors"

	"gorm.io/gorm"
	"github.com/yi-nology/octopus-v2/internal/kernel/transaction"
	"github.com/yi-nology/octopus-v2/internal/modules/channel/domain"
	"github.com/yi-nology/octopus-v2/internal/modules/channel/port"
)

type Repository struct{ db *gorm.DB }
func NewRepository(db *gorm.DB) *Repository { return &Repository{db: db} }
func (r *Repository) dbc(ctx context.Context) *gorm.DB {
	if tx, ok := transaction.TxFrom(ctx); ok { return tx.(*gorm.DB).WithContext(ctx) }
	return r.db.WithContext(ctx)
}
func (r *Repository) Create(ctx context.Context, ch *domain.Channel, cred *domain.Credential) error {
	cfg, _ := json.Marshal(ch.Config)
	err := r.dbc(ctx).Transaction(func(tx *gorm.DB) error {
		m := ChannelModel{PublicID: ch.PublicID, OwnerID: ch.OwnerID, Name: ch.Name, Type: ch.Type, Status: string(ch.Status), ConfigJSON: cfg, CreatedAt: ch.CreatedAt, UpdatedAt: ch.UpdatedAt}
		if err := tx.Create(&m).Error; err != nil { return err }
		ch.ID = m.ID
		return tx.Create(&CredentialModel{ChannelID: m.ID, Ciphertext: cred.Ciphertext, KeyVersion: cred.KeyVersion, UpdatedAt: ch.UpdatedAt}).Error
	})
	if errors.Is(err, gorm.ErrDuplicatedKey) { return domain.ErrNameConflict }
	return err
}
func (r *Repository) GetByPublicID(ctx context.Context, ownerID, publicID string) (*domain.Channel, error) {
	var m ChannelModel
	q := r.dbc(ctx).Where("public_id = ?", publicID)
	if ownerID != "" { q = q.Where("owner_id = ?", ownerID) }
	if err := q.First(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) { return nil, domain.ErrNotFound }
		return nil, err
	}
	return toDomain(m), nil
}
func toDomain(m ChannelModel) *domain.Channel {
	var cfg map[string]any
	_ = json.Unmarshal(m.ConfigJSON, &cfg)
	return &domain.Channel{ID: m.ID, PublicID: m.PublicID, OwnerID: m.OwnerID, Name: m.Name, Type: m.Type, Status: domain.Status(m.Status), Config: cfg, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt}
}
```
- Implement `GetByID`, `List`（owner/all + type/status + count/limit/offset）、`Update`（事务更新 + credential upsert）、`Archive`、`GetCredential`。

- [ ] **Step 4: Test and commit**

`go test ./internal/modules/channel/adapter/mysql -v`
```bash
git add internal/modules/channel/adapter/mysql
git commit -m "feat(channel): mysql repository and migrations"
```

---

### Task 7: Channel application

**Files:** `internal/modules/channel/app/{app.go,app_test.go}`.

**Interfaces:** `app.New(repo port.Repository, cipher port.Cipher, catalog port.BotCatalog, ids id.Generator, clock clock.Clock) *App`；`CreateChannel`, `UpdateChannel`, `ArchiveChannel`, `GetChannel`, `ListChannels`, `TestChannel`, `GetSnapshot`, `GetSnapshotByID`；`ChannelDTO`。

- [ ] **Step 1: Write app test with fakes**

```go
package app

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yi-nology/octopus-v2/internal/kernel/clock"
	"github.com/yi-nology/octopus-v2/internal/kernel/id"
	"github.com/yi-nology/octopus-v2/internal/modules/channel/domain"
	"github.com/yi-nology/octopus-v2/internal/modules/channel/port"
	"github.com/yi-nology/octopus-v2/pkg/botplugin"
)

type fakeRepo struct {
	ch   *domain.Channel
	cred *domain.Credential
}
func (f *fakeRepo) Create(_ context.Context, c *domain.Channel, cr *domain.Credential) error {
	f.ch, f.cred = c, cr
	return nil
}
func (f *fakeRepo) Update(context.Context, *domain.Channel, *domain.Credential) error { return nil }
func (f *fakeRepo) GetByID(context.Context, uint64) (*domain.Channel, error) { return f.ch, nil }
func (f *fakeRepo) GetByPublicID(context.Context, string, string) (*domain.Channel, error) { return f.ch, nil }
func (f *fakeRepo) List(context.Context, port.ListFilter) ([]*domain.Channel, int64, error) {
	return []*domain.Channel{f.ch}, 1, nil
}
func (f *fakeRepo) Archive(context.Context, string, string) error { return nil }
func (f *fakeRepo) GetCredential(context.Context, uint64) (*domain.Credential, error) { return f.cred, nil }

type fakeCipher struct{}
func (fakeCipher) Encrypt(p []byte) ([]byte, string, error) { return append([]byte("enc:"), p...), "v1", nil }
func (fakeCipher) Decrypt(c []byte, _ string) ([]byte, error) { return c[4:], nil }

type fakeCatalog struct{ m botplugin.Manifest }
func (f fakeCatalog) List() []botplugin.Manifest { return []botplugin.Manifest{f.m} }
func (f fakeCatalog) Get(n string) (botplugin.Manifest, bool) { return f.m, n == f.m.Name }
func (f fakeCatalog) Validate(_ context.Context, _ string, c map[string]any) error {
	return f.m.ValidateConfig(c)
}

func TestCreateChannelSplitsSecret(t *testing.T) {
	repo := &fakeRepo{}
	m := botplugin.Manifest{
		APIVersion: botplugin.APIV1, ABIVersion: 1, Name: "webhook",
		Capabilities: botplugin.Capabilities{Send: true},
		Config: []botplugin.ConfigField{
			{Key: "url", Type: "string", Required: true},
			{Key: "secret", Type: "password"},
		},
		SecretFields: []string{"secret"},
	}
	a := New(repo, fakeCipher{}, fakeCatalog{m: m}, id.NewULID(), clock.System{})
	dto, err := a.CreateChannel(context.Background(), CreateChannelCommand{
		OwnerID: "u1", Name: "ch", Type: "webhook",
		Config: map[string]any{"url": "https://x", "secret": "s3"},
	})
	require.NoError(t, err)
	require.Equal(t, "******", dto.Config["secret"])
	require.NotContains(t, repo.ch.Config, "secret")
	var stored map[string]any
	require.NoError(t, json.Unmarshal(repo.cred.Ciphertext[4:], &stored))
	require.Equal(t, "s3", stored["secret"])
}
```

- [ ] **Step 2: Implement app**

`app.go`:
```go
package app

import (
	"context"
	"encoding/json"
	"time"

	"github.com/yi-nology/octopus-v2/internal/kernel/clock"
	kerrors "github.com/yi-nology/octopus-v2/internal/kernel/errors"
	"github.com/yi-nology/octopus-v2/internal/kernel/id"
	"github.com/yi-nology/octopus-v2/internal/modules/channel/domain"
	"github.com/yi-nology/octopus-v2/internal/modules/channel/port"
	"github.com/yi-nology/octopus-v2/pkg/botplugin"
)

type CreateChannelCommand struct {
	OwnerID string
	Name    string
	Type    string
	Config  map[string]any
}
type UpdateChannelCommand struct {
	OwnerID  string
	PublicID string
	Name     string
	Config   map[string]any
}
type ChannelDTO struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Type      string         `json:"type"`
	Status    string         `json:"status"`
	Config    map[string]any `json:"config"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
}

type App struct {
	repo    port.Repository
	cipher  port.Cipher
	catalog port.BotCatalog
	ids     id.Generator
	clock   clock.Clock
}
func New(repo port.Repository, cipher port.Cipher, catalog port.BotCatalog, ids id.Generator, clk clock.Clock) *App {
	return &App{repo: repo, cipher: cipher, catalog: catalog, ids: ids, clock: clk}
}
func (a *App) CreateChannel(ctx context.Context, cmd CreateChannelCommand) (*ChannelDTO, error) {
	m, ok := a.catalog.Get(cmd.Type)
	if !ok { return nil, domain.ErrTypeUnknown }
	if err := a.catalog.Validate(ctx, cmd.Type, cmd.Config); err != nil {
		return nil, kerrors.Wrap(kerrors.CodeChannelConfigInvalid, err.Error(), err)
	}
	public, secret := splitConfig(cmd.Config, m.SecretFields)
	now := a.clock.Now()
	ch, err := domain.NewChannel(a.ids.New(), cmd.OwnerID, cmd.Name, cmd.Type, public, now)
	if err != nil { return nil, kerrors.Wrap(kerrors.CodeInvalidArgument, err.Error(), err) }
	cred, err := a.encrypt(secret)
	if err != nil { return nil, err }
	if err := a.repo.Create(ctx, ch, cred); err != nil { return nil, err }
	return toDTO(ch, m, presentSecrets(cmd.Config, m.SecretFields)...), nil
}
func (a *App) encrypt(secret map[string]any) (*domain.Credential, error) {
	raw, _ := json.Marshal(secret)
	ct, version, err := a.cipher.Encrypt(raw)
	if err != nil { return nil, kerrors.Wrap(kerrors.CodeInternal, "encrypt credential failed", err) }
	return &domain.Credential{Ciphertext: ct, KeyVersion: version}, nil
}
func splitConfig(cfg map[string]any, secretFields []string) (map[string]any, map[string]any) {
	public, secret := map[string]any{}, map[string]any{}
	isSecret := map[string]bool{}
	for _, k := range secretFields { isSecret[k] = true }
	for k, v := range cfg {
		if isSecret[k] { secret[k] = v } else { public[k] = v }
	}
	return public, secret
}
func toDTO(ch *domain.Channel, m botplugin.Manifest, secretPresent ...string) *ChannelDTO {
	cfg := map[string]any{}
	for k, v := range ch.Config { cfg[k] = v }
	for _, k := range secretPresent { cfg[k] = "******" }
	return &ChannelDTO{ID: ch.PublicID, Name: ch.Name, Type: ch.Type, Status: string(ch.Status), Config: cfg, CreatedAt: ch.CreatedAt, UpdatedAt: ch.UpdatedAt}
}
func presentSecrets(cfg map[string]any, fields []string) []string {
	var out []string
	for _, k := range fields {
		if v, ok := cfg[k]; ok && v != nil && v != "" { out = append(out, k) }
	}
	return out
}
```
- `CreateChannel` 调 `toDTO(ch, m, presentSecrets(cmd.Config, m.SecretFields)...)`；`GetChannel` 从 snapshot.Secret 的键传；`ListChannels` 传 `m.SecretFields...`（列表只表达“有密钥字段”，不回显值）；`UpdateChannel` 同 Create。
- Implement `Update`（掩码值复用旧凭据）、`GetChannel`、`ListChannels`（`pagination.Result[ChannelDTO]`）、`ArchiveChannel`、`TestChannel`、`GetSnapshot`、`GetSnapshotByID`。

- [ ] **Step 3: Test and commit**

`go test ./internal/modules/channel/app -v`
```bash
git add internal/modules/channel/app
git commit -m "feat(channel): application use cases with secret split, snapshots and scope"
```

---

### Task 8: Channel HTTP + static catalog

**Files:** `internal/modules/channel/adapter/catalog/static.go`, `internal/modules/channel/transport/http/{handler.go,handler_test.go}`.

**Interfaces:** `catalog.NewStatic() *Static`；`transport.New(app *app.App, catalog port.BotCatalog) *Handler`；`Handler.Register(*server.Hertz)`。

- [ ] **Step 1: Static catalog**

`static.go`: 4 manifests (`webhook`, `feishu_bot`, `telegram`, `onebot`) per spec Appendix B/C；实现 `List/Get/Validate`。

- [ ] **Step 2: HTTP tests**

```go
func TestBotsAndCreateChannel(t *testing.T) {
	h := newTestHandler(t)
	resp := ut.PerformRequest(h.engine.Engine, "GET", "/api/v1/bots", nil)
	require.Equal(t, 200, resp.Code)
	require.Contains(t, resp.Body.String(), `"webhook"`)

	body := []byte(`{"name":"ch","type":"webhook","config":{"url":"https://example.com"}}`)
	resp = ut.PerformRequest(h.engine.Engine, "POST", "/api/v1/channels",
		&ut.Body{Body: bytes.NewBuffer(body), Len: len(body)},
		ut.Header{Key: "Content-Type", Value: "application/json"})
	require.Equal(t, 201, resp.Code)
}
```
> `ut` 是 `github.com/cloudwego/hertz/pkg/common/ut`（v0.10.6 的实际 API：`PerformRequest(*route.Engine, method, url, *ut.Body, ...ut.Header)`），`h.engine` 类型为 `*server.Hertz`，其内嵌 `Engine` 字段。实现时以此签名为准。
- `newTestHandler` builds SQLite + migrations + real repo + fake cipher + static catalog + real app + handler + auth middleware；覆盖 list/get/patch/delete/test。

- [ ] **Step 3: Implement handler**

```go
r.GET("/api/v1/bots", h.listBots)
r.POST("/api/v1/channels", h.createChannel)
r.GET("/api/v1/channels", h.listChannels)
r.GET("/api/v1/channels/:id", h.getChannel)
r.PATCH("/api/v1/channels/:id", h.updateChannel)
r.DELETE("/api/v1/channels/:id", h.archiveChannel)
r.POST("/api/v1/channels/:id/test", h.testChannel)
```
- `createChannel` bind `{name,type,config}`；`auth.From(c).UserID`；`httpserver.Created`。
- `listChannels` query type/status/page/page_size；admin `All=true`；`httpserver.OK` 返回 `pagination.Result`。
- `get/update/archive/test` 用 `c.Param("id")` 与 owner scope。

- [ ] **Step 4: Test and commit**

`go test ./internal/modules/channel/... -v`
```bash
git add internal/modules/channel/adapter/catalog internal/modules/channel/transport
git commit -m "feat(channel): HTTP API and static bot catalog"
```

---

### Task 9: Template module

**Files:** `internal/modules/template/domain/template.go` + test, `port/ports.go`, `adapter/mysql/{model.go,migrations.go,repo.go,repo_test.go}`, `app/{app.go,renderer.go,app_test.go}`, `transport/http/handler.go` + test.

**Interfaces:** `domain.Template/NewTemplate`；`port.Repository/Renderer`；`mysql.NewRepository/Migrations`；`app.New(repo, ids, clock) *App`；`App.RenderByID(ctx, ownerID, publicID string, vars map[string]any) (string, error)`（implements `port.Renderer`）；HTTP CRUD。

- [ ] **Step 1: Renderer test**

```go
func TestRenderByID(t *testing.T) {
	repo := &fakeRepo{tpl: &domain.Template{Content: "# {{.title}}\n{{.body}}", Variables: []string{"title", "body"}}}
	a := New(repo, id.NewULID(), clock.System{})
	out, err := a.RenderByID(context.Background(), "u1", "01JT", map[string]any{"title": "T", "body": "B"})
	require.NoError(t, err)
	require.Equal(t, "# T\nB", out)
	_, err = a.RenderByID(context.Background(), "u1", "01JT", map[string]any{"title": "T"})
	require.Error(t, err)
}
```
- 渲染器 `text/template.New("t").Option("missingkey=error").Parse(content)` + `Execute`；声明变量缺失 → `CodeTemplateRenderFailed`。

- [ ] **Step 2: Model/migration/repo**

```go
type TemplateModel struct {
	ID            uint64         `gorm:"primaryKey;autoIncrement"`
	PublicID      string         `gorm:"type:char(26);uniqueIndex;not null"`
	OwnerID       string         `gorm:"type:varchar(64);not null;uniqueIndex:uk_template_owner_name,priority:1;index:idx_template_owner_status,priority:1"`
	Name          string         `gorm:"type:varchar(128);not null;uniqueIndex:uk_template_owner_name,priority:2"`
	Description   string         `gorm:"type:varchar(512);not null;default:''"`
	Content       string         `gorm:"type:mediumtext;not null"`
	VariablesJSON datatypes.JSON `gorm:"type:json;not null"`
	Status        string         `gorm:"type:varchar(16);not null;index:idx_template_owner_status,priority:2"`
	Version       int            `gorm:"not null;default:1"`
	CreatedAt     time.Time      `gorm:"type:datetime(3);not null"`
	UpdatedAt     time.Time      `gorm:"type:datetime(3);not null"`
}
func (TemplateModel) TableName() string { return "templates" }
```
- Migration ID `20261209_02_template`；repo CRUD/scope；unique name → `domain.ErrNameConflict`。

- [ ] **Step 3: App + HTTP**

- App：Create/Update/Get/List/Archive/RenderByID；owner scope；DTO。
- HTTP：`/api/v1/templates` CRUD；请求 `{name,description,content,variables}`；list 过滤/分页。
- 测试：app fake repo + handler SQLite。

- [ ] **Step 4: Test and commit**

`go test ./internal/modules/template/... -v`
```bash
git add internal/modules/template
git commit -m "feat(template): domain, repository, renderer and HTTP API"
```

---

### Task 10: Delivery domain + repository

**Files:** `internal/modules/delivery/domain/{job.go,attempt.go,retry.go,job_test.go,retry_test.go}`, `port/ports.go`, `adapter/mysql/{model.go,migrations.go,repo.go,repo_test.go}`.

**Interfaces:** `domain.Job/Attempt/RetryPolicy`；`port.JobRepository/AttemptRepository/Notifier/Message/Result`；`mysql.NewRepository/Migrations`。

- [ ] **Step 1: Retry + job state tests**

```go
func TestRetryDelay(t *testing.T) {
	p := RetryPolicy{MaxAttempts: 5, Base: time.Second, Max: 5 * time.Minute}
	require.Equal(t, time.Second, p.Delay(1, 0))
	require.Equal(t, 2*time.Second, p.Delay(2, 0))
	require.Equal(t, 10*time.Second, p.Delay(1, 10*time.Second))
	require.Equal(t, 5*time.Minute, p.Delay(20, 0))
}

func TestJobTransitions(t *testing.T) {
	j := NewJob("01J", "u1", 1, "", Payload{Content: "x"}, 5, time.Now())
	require.NoError(t, j.MarkProcessing(time.Now()))
	require.Equal(t, JobProcessing, j.Status)
	j.Succeed(time.Now())
	require.Equal(t, JobSucceeded, j.Status)
}
```

- [ ] **Step 2: Implement domain**

- `JobStatus`: pending/processing/succeeded/failed/canceled；`AttemptStatus`: success/failed。
- `Payload{Content,Format string}`；`Job{ID,PublicID,OwnerID,ChannelID,TemplateID *uint64,IdempotencyKey string,Status,Payload,AttemptCount,MaxAttempts,NextAttemptAt,LastErrorCode,LastErrorMessage,CreatedAt,UpdatedAt,StartedAt,FinishedAt}`。
- `NewJob`/`MarkProcessing`/`Succeed`/`Fail`/`ScheduleRetry`，非法迁移返回错误。
- `RetryPolicy.Delay(attempt int, retryAfter time.Duration) time.Duration`：`base * 2^(attempt-1)`，cap max；`retryAfter>0` 优先，仍 cap max。
- `Attempt{JobID,AttemptNo,Status,HTTPStatus,DurationMS,ResponseExcerpt,ErrorCode,ErrorMessage,StartedAt,FinishedAt}`。

- [ ] **Step 3: Ports**

```go
type Message struct {
	Content  string
	Format   string
	Metadata map[string]any
}
type Result struct {
	StatusCode int
	Body       string
	RetryAfter time.Duration
}
type Notifier interface {
	Send(ctx context.Context, bot string, config map[string]any, msg Message) (Result, error)
}
type JobRepository interface {
	Create(ctx context.Context, j *domain.Job) error
	GetByID(ctx context.Context, id uint64) (*domain.Job, error)
	GetByPublicID(ctx context.Context, ownerID, publicID string) (*domain.Job, error)
	GetByIdempotency(ctx context.Context, channelID uint64, key string) (*domain.Job, error)
	ClaimNext(ctx context.Context, limit int, now time.Time) ([]*domain.Job, error)
	MarkSucceeded(ctx context.Context, id uint64, now time.Time) error
	MarkFailed(ctx context.Context, id uint64, now time.Time, code, msg string) error
	ScheduleRetry(ctx context.Context, id uint64, next time.Time, code, msg string) error
	RequeueStale(ctx context.Context, before time.Time) (int64, error)
}
type AttemptRepository interface {
	Create(ctx context.Context, a *domain.Attempt) error
	ListByJobID(ctx context.Context, jobID uint64) ([]*domain.Attempt, error)
}
```

- [ ] **Step 4: Models/migration/repo**

- `SendJobModel` 按 spec：`PayloadJSON`、`TemplateID *uint64`、`IdempotencyKey *string`、时间指针。
- `SendAttemptModel`。
- Migration ID `20261209_03_delivery`。
- `ClaimNext` 事务内 CAS 逐行：
```go
tx.Transaction(func(tx *gorm.DB) error {
	var rows []SendJobModel
	if err := tx.Where("status = ? AND next_attempt_at <= ?", "pending", now).
		Order("next_attempt_at").Limit(limit).Find(&rows).Error; err != nil { return err }
	for _, row := range rows {
		res := tx.Model(&SendJobModel{}).
			Where("id = ? AND status = ?", row.ID, "pending").
			Updates(map[string]any{
				"status": "processing", "started_at": now,
				"attempt_count": row.AttemptCount + 1,
			})
		if res.RowsAffected == 1 {
			row.Status = "processing"; row.AttemptCount++
			out = append(out, toJob(row))
		}
	}
	return nil
})
```
- `Create` duplicate → `CodeIdempotencyConflict`；`RequeueStale` 把 processing 超时行放回 pending；测试覆盖。

- [ ] **Step 5: Test and commit**

`go test ./internal/modules/delivery/... -v`
```bash
git add internal/modules/delivery
git commit -m "feat(delivery): send job/attempt domain, repository and migrations"
```

---

### Task 11: Delivery application + worker

**Files:** `internal/modules/delivery/app/{app.go,app_test.go}`, `internal/modules/delivery/adapter/notifier/noop.go`, `internal/modules/delivery/adapter/worker/{worker.go,worker_test.go}`.

**Interfaces:** `app.New(jobs port.JobRepository, attempts port.AttemptRepository, channels channelport.Reader, templates templateport.Renderer, notifier port.Notifier, ids id.Generator, clock clock.Clock, policy domain.RetryPolicy) *App`；`Enqueue`, `ProcessJob`, `Get`；`NoopNotifier`；`worker.New(app, jobs, cfg, clock) *Worker`；`Run(ctx) error`。

- [ ] **Step 1: App tests with fakes**

覆盖：
- Enqueue 渲染后创建 pending job；幂等键冲突返回已有 job。
- ProcessJob 调 notifier、写 attempt、标记 succeeded。
- notifier 失败/429/5xx → 未达上限 schedule retry；达上限 failed。
- 通道 disabled → 终态失败。

- [ ] **Step 2: Implement app**

```go
type EnqueueCommand struct {
	OwnerID, ChannelID, TemplateID string
	Variables                      map[string]any
	IdempotencyKey                 string
}
type JobDTO struct {
	ID            string    `json:"id"`
	Status        string    `json:"status"`
	AttemptCount  int       `json:"attempt_count"`
	LastErrorCode string    `json:"last_error_code,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
}
type JobDetailDTO struct {
	JobDTO
	Attempts []AttemptDTO `json:"attempts"`
}

func (a *App) Enqueue(ctx context.Context, cmd EnqueueCommand) (*JobDTO, error) {
	ch, err := a.channels.GetSnapshot(ctx, cmd.OwnerID, cmd.ChannelID)
	if err != nil { return nil, err }
	if ch.Status != "enabled" { return nil, kerrors.New(kerrors.CodeChannelDisabled, "channel is disabled") }
	content, err := a.templates.RenderByID(ctx, cmd.OwnerID, cmd.TemplateID, cmd.Variables)
	if err != nil { return nil, err }
	now := a.clock.Now()
	j := domain.NewJob(a.ids.New(), cmd.OwnerID, ch.ID, cmd.IdempotencyKey,
		domain.Payload{Content: content, Format: "text"}, a.policy.MaxAttempts, now)
	if err := a.jobs.Create(ctx, j); err != nil {
		if kerrors.CodeOf(err) == kerrors.CodeIdempotencyConflict && cmd.IdempotencyKey != "" {
			existing, e := a.jobs.GetByIdempotency(ctx, ch.ID, cmd.IdempotencyKey)
			if e == nil { return toJobDTO(existing), nil }
		}
		return nil, err
	}
	return toJobDTO(j), nil
}
func (a *App) ProcessJob(ctx context.Context, id uint64) error {
	j, err := a.jobs.GetByID(ctx, id)
	if err != nil { return err }
	if j.Status != domain.JobProcessing { return nil }
	ch, err := a.channels.GetSnapshotByID(ctx, j.ChannelID)
	if err != nil || ch.Status != "enabled" {
		return a.fail(ctx, j, "channel_unavailable", "channel unavailable")
	}
	start := a.clock.Now()
	res, sendErr := a.notifier.Send(ctx, ch.Type, merge(ch.Config, ch.Secret),
		port.Message{Content: j.Payload.Content, Format: j.Payload.Format})
	finish := a.clock.Now()

	ok := sendErr == nil && res.StatusCode < 400
	status, code, msg := domain.AttemptSuccess, "", ""
	retryable := false
	if !ok {
		status = domain.AttemptFailed
		code, msg, retryable = classify(sendErr, res)
	}
	_ = a.attempts.Create(ctx, domain.NewAttempt(j.ID, j.AttemptCount, status, res, sendErr, start, finish))
	if ok { return a.jobs.MarkSucceeded(ctx, j.ID, finish) }
	if !retryable || j.AttemptCount >= j.MaxAttempts {
		return a.jobs.MarkFailed(ctx, j.ID, finish, code, msg)
	}
	next := finish.Add(a.policy.Delay(j.AttemptCount, res.RetryAfter))
	return a.jobs.ScheduleRetry(ctx, j.ID, next, code, msg)
}
```
- `classify` 返回 `(code, message string, retryable bool)`：网络错误/超时、429、5xx → true；其余 4xx 与插件业务拒绝 → false；`channel_unavailable` 由上面的分支直接终态失败。
- `Get`：job + attempts；owner scope。
- `merge`：config + secret。

- [ ] **Step 3: Noop notifier + worker**

`noop.go`：
```go
type Noop struct{ mu sync.Mutex; Sent []port.Message }
func (n *Noop) Send(_ context.Context, _ string, _ map[string]any, m port.Message) (port.Result, error) {
	n.mu.Lock(); defer n.mu.Unlock()
	n.Sent = append(n.Sent, m)
	return port.Result{StatusCode: 200}, nil
}
```
`worker.go`：
```go
type Worker struct {
	app      *app.App
	jobs     port.JobRepository
	interval time.Duration
	stale    time.Duration
	batch    int
	clock    clock.Clock
}
func (w *Worker) Run(ctx context.Context) error {
	t := time.NewTicker(w.interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done(): return ctx.Err()
		case <-t.C: w.tick(ctx)
		}
	}
}
func (w *Worker) tick(ctx context.Context) {
	now := w.clock.Now()
	_, _ = w.jobs.RequeueStale(ctx, now.Add(-w.stale))
	jobs, err := w.jobs.ClaimNext(ctx, w.batch, now)
	if err != nil { return }
	for _, j := range jobs { _ = w.app.ProcessJob(ctx, j.ID) }
}
```
- worker 测试：fake repos + real app；一次 tick 投递并 MarkSucceeded。

- [ ] **Step 4: Test and commit**

`go test ./internal/modules/delivery/... -v`
```bash
git add internal/modules/delivery/app internal/modules/delivery/adapter
git commit -m "feat(delivery): outbox application, retry and worker"
```

---

### Task 12: Delivery HTTP + composition root + OpenAPI + E2E

**Files:** `internal/modules/delivery/transport/http/{handler.go,handler_test.go}`, `cmd/octopusd/main.go`（wire）, `cmd/octopus-migrate/main.go`, `migrations/all.go`, `api/openapi/octopus.v1.yaml`, `tests/e2e/send_test.go`, `internal/platform/logging/logging.go`, `Dockerfile`, `README.md`, `.github/workflows/ci.yml`（Docker job）.

**Interfaces:** `deliveryhttp.New(app *app.App) *Handler`；`Register(*server.Hertz)`；`main` 装配 config/db/repos/catalog/apps/handlers/worker。

- [ ] **Step 1: Delivery HTTP test**

- POST `/api/v1/sends` → 202，body 含 job id/status。
- GET `/api/v1/sends/{id}` → job + attempts。
- SQLite + real repos/apps + fake notifier。

- [ ] **Step 2: Implement handler**

```go
r.POST("/api/v1/sends", h.enqueue)
r.GET("/api/v1/sends/:id", h.get)
```
```go
type enqueueRequest struct {
	ChannelID      string         `json:"channel_id"`
	TemplateID     string         `json:"template_id"`
	Variables      map[string]any `json:"variables"`
	IdempotencyKey string         `json:"idempotency_key"`
}
func (h *Handler) enqueue(ctx context.Context, c *app.RequestContext) {
	var req enqueueRequest
	if err := c.BindAndValidate(&req); err != nil {
		httpserver.Fail(c, kerrors.Wrap(kerrors.CodeInvalidArgument, err.Error(), err)); return
	}
	dto, err := h.app.Enqueue(ctx, app.EnqueueCommand{
		OwnerID: auth.From(c).UserID, ChannelID: req.ChannelID,
		TemplateID: req.TemplateID, Variables: req.Variables, IdempotencyKey: req.IdempotencyKey,
	})
	if err != nil { httpserver.Fail(c, err); return }
	httpserver.Accepted(c, dto)
}
```

- [ ] **Step 3: Composition root**

`cmd/octopusd/main.go`：
```go
func main() {
	cfgPath := flag.String("config", "etc/config-local.yaml", "config")
	flag.Parse()
	cfg, err := config.Load(*cfgPath)
	if err != nil { log.Fatal(err) }
	db, err := database.Open(cfg.Database)
	if err != nil { log.Fatal(err) }
	cipher, err := secretx.NewCipher(cfg.Encryption.Key, cfg.Encryption.OldKeys)
	if err != nil { log.Fatal(err) }

	channelRepo := channelmysql.NewRepository(db)
	templateRepo := templatemysql.NewRepository(db)
	deliveryRepo := deliverymysql.NewRepository(db)
	catalog := catalog.NewStatic() // Plan 2: wasm host
	channelApp := channelapp.New(channelRepo, cipher, catalog, id.NewULID(), clock.System{})
	templateApp := templateapp.New(templateRepo, id.NewULID(), clock.System{})
	notifier := notifier.NewNoop() // Plan 2: wasm host
	deliveryApp := deliveryapp.New(deliveryRepo, deliveryRepo, channelApp, templateApp,
		notifier, id.NewULID(), clock.System{}, domain.RetryPolicy{
			MaxAttempts: cfg.Outbox.MaxAttempts, Base: time.Second, Max: 5 * time.Minute,
		})

	h := httpserver.New(cfg.Server)
	h.Use(auth.Middleware(cfg.Auth))
	hmetrics.Init("octopus-v2")
	h.GET("/metrics", hmetrics.MetricsHandler())
	channelhttp.New(channelApp, catalog).Register(h)
	templatehttp.New(templateApp).Register(h)
	deliveryhttp.New(deliveryApp).Register(h)
	h.GET("/healthz", func(ctx context.Context, c *app.RequestContext) { httpserver.OK(c, map[string]string{"status": "ok"}) })
	h.GET("/readyz", func(ctx context.Context, c *app.RequestContext) {
		sqlDB, _ := db.DB(); if err := sqlDB.PingContext(ctx); err != nil { c.Status(503); return }
		httpserver.OK(c, map[string]string{"status": "ready"})
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	w := worker.New(deliveryApp, deliveryRepo, cfg.Outbox, clock.System{})
	go async.GoSafe(ctx, "outbox", w.Run) // 实际签名按 oekit concurrency/async 调整
	h.Spin()
}
```
- `main.go` imports include `hmetrics "github.com/oekit/hertz/metrics"`、`async "github.com/oekit/concurrency/async"`；`hmetrics.Init("octopus-v2")` 注册 Go/Process/BuildInfo 指标。
- 若 `async` API 不同，执行时以 `go doc github.com/oekit/concurrency/async` 为准；仍禁止裸 `go func`。`async.Supervise(ctx, w.Run)` 的实际签名是 `Supervise(ctx, loop func(ctx) error, opts ...SuperviseOption) *Supervision`。
- `logging.go`：按 `go doc github.com/oekit/logx` 初始化；P0 至少 `slog` JSON。
- `octopus-migrate`：`database.Migrate(db, migrations.All())`。
```go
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
	if err != nil { log.Fatal(err) }
	db, err := database.Open(cfg.Database)
	if err != nil { log.Fatal(err) }
	if err := database.Migrate(db, migrations.All()); err != nil { log.Fatal(err) }
	log.Println("migrations applied")
}
```
- `migrations/all.go`：append channel/template/delivery `Migrations()`。

- [ ] **Step 4: OpenAPI + E2E**

`api/openapi/octopus.v1.yaml` 覆盖：
- `/api/v1/bots`、`/channels` CRUD/test、`/templates` CRUD、`/sends`、`/sends/{id}`、`/healthz`、`/readyz`、`/metrics`。
- 包络 schema `Envelope{data,error,request_id}`、`Error{code,message,details}`。
- Bearer JWT + `X-Auth-*` 说明；本地 `dev_user_id` fallback。

`tests/e2e/send_test.go`：
1. SQLite + migrations。
2. 装配 real repos/apps + `Noop` notifier + Hertz handler + auth dev。
3. `POST /channels`（webhook）→ 201。
4. `POST /templates`（`hello {{.name}}`）→ 201。
5. `POST /sends` → 202。
6. 手动调 worker 一次 tick（或直接 `deliveryApp.ProcessJob`）。
7. 断言 notifier 收到 `hello octopus`；`GET /sends/{id}` status=succeeded、attempts=1。

- [ ] **Step 5: Docker + docs + final verify**

`Dockerfile` multi-stage：Go build `CGO_ENABLED=0`，distroless/static non-root，`EXPOSE 8080`，`ENTRYPOINT ["/octopusd"]`。
`README.md`：架构、5 分钟跑通、API 示例、Plan 1/2 状态。
CI：加 `docker build` job。

```bash
gofmt -w .
go vet ./...
go test -race ./...
staticcheck ./...
govulncheck ./...
docker build -t octopus-v2:dev .
```

- [ ] **Step 6: Commit**

```bash
git add .
git commit -m "feat: wire foundation + messaging core, openapi, e2e and docker"
```

---

## Self-Review Checklist

- [ ] 每个 module 的 `port` 不被 adapter 反向依赖；`platform` 不 import `modules`。
- [ ] 所有公开 ID 都是 ULID；DB 内 `BIGINT` 不出现在 API。
- [ ] 每个错误都有稳定 code；HTTP 映射与 OpenAPI 一致。
- [ ] 凭据加密、掩码、scope 三处都有测试。
- [ ] outbox CAS、重试上限、stale 回收、幂等唯一约束都有测试。
- [ ] `go test -race ./...` 全绿；`go vet`、`staticcheck`、`govulncheck` 无 error。

## Execution Handoff

Plan complete and saved to `docs/superpowers/plans/2026-12-09-octopus-v2-p0-plan1-foundation.md`.

Two execution options:

1. **Subagent-Driven (recommended)** — 每个 task 派一个 fresh subagent，task 间 review，快速迭代。
2. **Inline Execution** — 在当前会话按 executing-plans 批量执行，checkpoint 时 review。

Plan 2（WASM Bot Runtime + SDK + 4 bots）会在 Plan 1 落地后单独写，复用本计划的 `Notifier`/`BotCatalog` 端口，不改业务层。