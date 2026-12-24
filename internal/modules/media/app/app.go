// Package app 媒体附件：上传 / 读取 / 列表 / 删除 + 投递用 base64 解析。
package app

import (
	"context"
	"encoding/base64"
	"strings"
	"time"

	"github.com/yi-nology/octopus/internal/kernel/clock"
	"github.com/yi-nology/octopus/internal/kernel/id"
	"github.com/yi-nology/octopus/internal/kernel/pagination"
	"github.com/yi-nology/octopus/internal/modules/media/domain"
	"github.com/yi-nology/octopus/internal/modules/media/port"
)

// MaxSize 与 domain 同值（传输层引用用，避免 transport 依赖 domain 细节）。
const MaxSize = domain.MaxSize

type App struct {
	repo  port.Repository
	ids   id.Generator
	clock clock.Clock
}

func New(repo port.Repository, ids id.Generator, clk clock.Clock) *App {
	return &App{repo: repo, ids: ids, clock: clk}
}

type AssetDTO struct {
	ID          string    `json:"id"`
	Filename    string    `json:"filename"`
	ContentType string    `json:"content_type"`
	Size        int       `json:"size"`
	CreatedAt   time.Time `json:"created_at"`
}

func toDTO(a *domain.Asset) AssetDTO {
	return AssetDTO{
		ID: a.PublicID, Filename: a.Filename, ContentType: a.ContentType,
		Size: a.Size, CreatedAt: a.CreatedAt,
	}
}

// Upload 校验并入库；返回 DTO。
func (a *App) Upload(ctx context.Context, ownerID, filename, contentType string, data []byte) (*AssetDTO, error) {
	filename = strings.TrimSpace(filename)
	if err := domain.ValidateUpload(filename, contentType, len(data)); err != nil {
		return nil, err
	}
	normalizedType, err := domain.NormalizeContentType(contentType)
	if err != nil {
		return nil, err
	}
	contentType = normalizedType
	asset := &domain.Asset{
		PublicID: a.ids.New(), OwnerID: ownerID, Filename: filename,
		ContentType: contentType, Size: len(data), Data: data,
		CreatedAt: a.clock.Now(),
	}
	if err := a.repo.Create(ctx, asset); err != nil {
		return nil, err
	}
	dto := toDTO(asset)
	return &dto, nil
}

// Get 取完整附件（含字节），owner 空 = admin 全量 scope。
func (a *App) Get(ctx context.Context, ownerID, publicID string) (*domain.Asset, error) {
	return a.repo.GetByPublicID(ctx, ownerID, publicID)
}

func (a *App) List(ctx context.Context, ownerID string, all bool, page pagination.Page) (pagination.Result[AssetDTO], error) {
	rows, total, err := a.repo.ListHead(ctx, ownerID, all, page.Page, page.Size)
	if err != nil {
		return pagination.Result[AssetDTO]{}, err
	}
	items := make([]AssetDTO, 0, len(rows))
	for _, r := range rows {
		items = append(items, toDTO(r))
	}
	return pagination.Result[AssetDTO]{
		Items:      items,
		Pagination: pagination.Meta{Page: page.Page, PageSize: page.Size, Total: total},
	}, nil
}

func (a *App) Delete(ctx context.Context, ownerID, publicID string) error {
	return a.repo.Delete(ctx, ownerID, publicID)
}

// ResolveBase64 投递侧读取附件 → base64（delivery media resolver 实现）。
func (a *App) ResolveBase64(ctx context.Context, ownerID, publicID string) (b64, filename, contentType string, err error) {
	asset, err := a.repo.GetByPublicID(ctx, ownerID, publicID)
	if err != nil {
		return "", "", "", err
	}
	return base64.StdEncoding.EncodeToString(asset.Data), asset.Filename, asset.ContentType, nil
}
