package mysql

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"

	"github.com/yi-nology/octopus/internal/kernel/transaction"
	"github.com/yi-nology/octopus/internal/modules/template/domain"
	"github.com/yi-nology/octopus/internal/modules/template/port"
)

type Repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository { return &Repository{db: db} }

func (r *Repository) dbc(ctx context.Context) *gorm.DB {
	if tx, ok := transaction.TxFrom(ctx); ok {
		return tx.(*gorm.DB).WithContext(ctx)
	}
	return r.db.WithContext(ctx)
}

func (r *Repository) Create(ctx context.Context, t *domain.Template) error {
	vars, _ := json.Marshal(t.Variables)
	m := TemplateModel{
		PublicID: t.PublicID, OwnerID: t.OwnerID, Name: t.Name, Description: t.Description,
		Content: t.Content, VariablesJSON: vars, Status: string(t.Status),
		Visibility: visibilityOrDefault(t.Visibility), Version: t.Version,
		CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt,
	}
	if err := r.dbc(ctx).Create(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			return domain.ErrNameConflict
		}
		return err
	}
	t.ID = m.ID
	return nil
}

func (r *Repository) Update(ctx context.Context, t *domain.Template) error {
	vars, _ := json.Marshal(t.Variables)
	q := r.dbc(ctx).Model(&TemplateModel{}).Where("id = ?", t.ID)
	if t.OwnerID != "" {
		q = q.Where("owner_id = ?", t.OwnerID)
	}
	res := q.Updates(map[string]any{
		"name": t.Name, "description": t.Description, "content": t.Content,
		"variables_json": vars, "status": string(t.Status),
		"visibility": visibilityOrDefault(t.Visibility), "version": t.Version,
		"updated_at": t.UpdatedAt,
	})
	if res.Error != nil {
		if errors.Is(res.Error, gorm.ErrDuplicatedKey) {
			return domain.ErrNameConflict
		}
		return res.Error
	}
	if res.RowsAffected == 0 {
		var exists int64
		cq := r.dbc(ctx).Model(&TemplateModel{}).Where("id = ?", t.ID)
		if t.OwnerID != "" {
			cq = cq.Where("owner_id = ?", t.OwnerID)
		}
		if err := cq.Count(&exists).Error; err != nil {
			return err
		}
		if exists == 0 {
			return domain.ErrNotFound
		}
	}
	return nil
}

func (r *Repository) GetByID(ctx context.Context, id uint64) (*domain.Template, error) {
	var m TemplateModel
	if err := r.dbc(ctx).First(&m, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return toDomain(m), nil
}

func (r *Repository) GetByPublicID(ctx context.Context, ownerID, publicID string) (*domain.Template, error) {
	var m TemplateModel
	q := r.dbc(ctx).Where("public_id = ?", publicID)
	if ownerID != "" {
		q = q.Where("owner_id = ?", ownerID)
	}
	if err := q.First(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return toDomain(m), nil
}

func (r *Repository) List(ctx context.Context, f port.ListFilter) ([]*domain.Template, int64, error) {
	q := r.dbc(ctx).Model(&TemplateModel{})
	if !f.All {
		q = q.Where("owner_id = ?", f.OwnerID)
	}
	if f.Status != "" {
		q = q.Where("status = ?", f.Status)
	}
	if f.Visibility != "" {
		q = q.Where("visibility = ?", f.Visibility)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []TemplateModel
	if err := q.Order("created_at DESC").Offset((f.Page - 1) * f.PageSize).Limit(f.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]*domain.Template, 0, len(rows))
	for _, m := range rows {
		out = append(out, toDomain(m))
	}
	return out, total, nil
}

func (r *Repository) Archive(ctx context.Context, ownerID, publicID string) error {
	q := r.dbc(ctx).Model(&TemplateModel{}).Where("public_id = ?", publicID)
	if ownerID != "" {
		q = q.Where("owner_id = ?", ownerID)
	}
	res := q.Updates(map[string]any{"status": string(domain.StatusArchived), "updated_at": time.Now().UTC()})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func toDomain(m TemplateModel) *domain.Template {
	var vars []string
	_ = json.Unmarshal(m.VariablesJSON, &vars)
	return &domain.Template{
		ID: m.ID, PublicID: m.PublicID, OwnerID: m.OwnerID, Name: m.Name, Description: m.Description,
		Content: m.Content, Variables: vars, Status: domain.Status(m.Status),
		Visibility: visibilityOf(m.Visibility), Version: m.Version,
		CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

// visibilityOrDefault 空值回落 private（防 Update 零值把已发布模板打回私有）。
func visibilityOrDefault(v domain.Visibility) string {
	if v == "" {
		return string(domain.VisibilityPrivate)
	}
	return string(v)
}

func visibilityOf(s string) domain.Visibility {
	if s == "" {
		return domain.VisibilityPrivate
	}
	return domain.Visibility(s)
}
