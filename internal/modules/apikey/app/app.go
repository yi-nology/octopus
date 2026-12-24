package app

import (
	"context"
	"crypto/hmac"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/yi-nology/octopus/internal/kernel/clock"
	kerrors "github.com/yi-nology/octopus/internal/kernel/errors"
	"github.com/yi-nology/octopus/internal/kernel/id"
	"github.com/yi-nology/octopus/internal/kernel/pagination"
	"github.com/yi-nology/octopus/internal/modules/apikey/domain"
	"github.com/yi-nology/octopus/internal/modules/apikey/port"
)

// touchThrottle last_used_at 回写节流窗口。
const touchThrottle = 60 * time.Second

const (
	maxKeyNameRunes = 128
	maxRatePerMin   = 60000
)

func validateKeyName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", kerrors.New(kerrors.CodeInvalidArgument, "name is required")
	}
	if utf8.RuneCountInString(name) > maxKeyNameRunes || strings.ContainsAny(name, "\r\n\x00") {
		return "", kerrors.New(kerrors.CodeInvalidArgument, "invalid name")
	}
	return name, nil
}

func validateRate(perMin int) error {
	if perMin < 0 || perMin > maxRatePerMin {
		return kerrors.New(kerrors.CodeInvalidArgument, "rate_limit_per_min out of range")
	}
	return nil
}

type CreateCommand struct {
	OwnerID         string
	Name            string
	RateLimitPerMin int
}

type UpdateCommand struct {
	OwnerID         string
	PublicID        string
	Name            string
	RateLimitPerMin *int
	Enabled         *bool
}

type APIKeyDTO struct {
	ID              string     `json:"id"`
	Name            string     `json:"name"`
	KeyPrefix       string     `json:"key_prefix"`
	RateLimitPerMin int        `json:"rate_limit_per_min"`
	Enabled         bool       `json:"enabled"`
	LastUsedAt      *time.Time `json:"last_used_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

type App struct {
	repo  port.Repository
	ids   id.Generator
	clock clock.Clock

	touchMu   sync.Mutex
	touchSeen map[string]time.Time // publicID -> 上次回写时刻（进程内节流）
}

func New(repo port.Repository, ids id.Generator, clk clock.Clock) *App {
	return &App{repo: repo, ids: ids, clock: clk, touchSeen: map[string]time.Time{}}
}

// Create 新建 key；返回 DTO 与**明文 key**（仅此一次）。
func (a *App) Create(ctx context.Context, cmd CreateCommand) (*APIKeyDTO, string, error) {
	name, err := validateKeyName(cmd.Name)
	if err != nil {
		return nil, "", err
	}
	if err := validateRate(cmd.RateLimitPerMin); err != nil {
		return nil, "", err
	}
	raw, err := domain.GenerateKey()
	if err != nil {
		return nil, "", err
	}
	now := a.clock.Now()
	k := &domain.APIKey{
		PublicID: a.ids.New(), OwnerID: cmd.OwnerID, Name: name,
		KeyHash: domain.HashKey(raw), KeyPrefix: domain.PrefixOf(raw),
		RateLimitPerMin: domain.NormalizeRate(cmd.RateLimitPerMin),
		Enabled:         true, CreatedAt: now, UpdatedAt: now,
	}
	if err := a.repo.Create(ctx, k); err != nil {
		return nil, "", err
	}
	return toDTO(k), raw, nil
}

func (a *App) List(ctx context.Context, ownerID string, all bool, page pagination.Page) (pagination.Result[APIKeyDTO], error) {
	rows, total, err := a.repo.List(ctx, ownerID, all, page.Page, page.Size)
	if err != nil {
		return pagination.Result[APIKeyDTO]{}, err
	}
	items := make([]APIKeyDTO, 0, len(rows))
	for _, k := range rows {
		items = append(items, *toDTO(k))
	}
	return pagination.Result[APIKeyDTO]{
		Items:      items,
		Pagination: pagination.Meta{Page: page.Page, PageSize: page.Size, Total: total},
	}, nil
}

func (a *App) Update(ctx context.Context, cmd UpdateCommand) (*APIKeyDTO, error) {
	k, err := a.repo.GetByPublicID(ctx, cmd.OwnerID, cmd.PublicID)
	if err != nil {
		return nil, err
	}
	if cmd.Name != "" {
		name, err := validateKeyName(cmd.Name)
		if err != nil {
			return nil, err
		}
		k.Name = name
	}
	if cmd.RateLimitPerMin != nil {
		if err := validateRate(*cmd.RateLimitPerMin); err != nil {
			return nil, err
		}
		k.RateLimitPerMin = domain.NormalizeRate(*cmd.RateLimitPerMin)
	}
	if cmd.Enabled != nil {
		k.Enabled = *cmd.Enabled
	}
	k.UpdatedAt = a.clock.Now()
	if err := a.repo.Update(ctx, k); err != nil {
		return nil, err
	}
	return toDTO(k), nil
}

func (a *App) Delete(ctx context.Context, ownerID, publicID string) error {
	return a.repo.Delete(ctx, ownerID, publicID)
}

// Authenticated 认证结果（中间件消费）。
type Authenticated struct {
	OwnerID   string
	PublicID  string
	RateLimit int
}

// Authenticate prefix 定位 + 常数时间哈希比对；无效/停用同一 401 语义。
func (a *App) Authenticate(ctx context.Context, rawKey string) (*Authenticated, error) {
	if len(rawKey) < len(domain.KeyPrefix)+4 {
		return nil, domain.ErrInvalidKey
	}
	// 常数时间比对：对每个候选做 hmac.Equal；用 key_prefix 索引缩小候选集
	candidates, err := a.repo.FindByPrefix(ctx, domain.PrefixOf(rawKey))
	if err != nil {
		return nil, err
	}
	given := domain.HashKey(rawKey)
	var matched *domain.APIKey
	for _, cand := range candidates {
		if hmac.Equal([]byte(cand.KeyHash), []byte(given)) {
			matched = cand
			break
		}
	}
	if matched == nil || !matched.Enabled {
		return nil, domain.ErrInvalidKey
	}
	return &Authenticated{
		OwnerID:   matched.OwnerID,
		PublicID:  matched.PublicID,
		RateLimit: domain.NormalizeRate(matched.RateLimitPerMin),
	}, nil
}

// TouchKey last_used_at 60s 节流回写（进程内节流 + 同步 UPDATE）。
func (a *App) TouchKey(ctx context.Context, publicID string) {
	now := a.clock.Now()
	a.touchMu.Lock()
	if last, ok := a.touchSeen[publicID]; ok && now.Sub(last) < touchThrottle {
		a.touchMu.Unlock()
		return
	}
	a.touchSeen[publicID] = now
	// 孤儿 key 回收：已删除/长期不用的 key 记录超过 10 个节流窗口后清掉，防 map 无限增长
	if len(a.touchSeen) > 4096 {
		for id, ts := range a.touchSeen {
			if now.Sub(ts) >= 10*touchThrottle {
				delete(a.touchSeen, id)
			}
		}
	}
	a.touchMu.Unlock()
	if err := a.repo.TouchLastUsed(ctx, publicID, now); err != nil {
		// 回写失败不影响请求
	}
}

func toDTO(k *domain.APIKey) *APIKeyDTO {
	return &APIKeyDTO{
		ID: k.PublicID, Name: k.Name, KeyPrefix: k.KeyPrefix,
		RateLimitPerMin: k.RateLimitPerMin, Enabled: k.Enabled, LastUsedAt: k.LastUsedAt,
		CreatedAt: k.CreatedAt, UpdatedAt: k.UpdatedAt,
	}
}
