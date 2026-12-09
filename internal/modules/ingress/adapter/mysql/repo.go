package mysql

import (
	"context"

	"gorm.io/gorm"

	"github.com/yi-nology/octopus-v2/internal/kernel/transaction"
)

// baseRepo 共享事务感知的 db 访问。
type baseRepo struct {
	db *gorm.DB
}

func (b *baseRepo) dbc(ctx context.Context) *gorm.DB {
	if tx, ok := transaction.TxFrom(ctx); ok {
		return tx.(*gorm.DB).WithContext(ctx)
	}
	return b.db.WithContext(ctx)
}
