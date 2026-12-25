package mysql

import (
	"context"

	"gorm.io/gorm"

)

// baseRepo 共享事务感知的 db 访问。
type baseRepo struct {
	db *gorm.DB
}

func (b *baseRepo) dbc(ctx context.Context) *gorm.DB {
	return b.db.WithContext(ctx)
}
