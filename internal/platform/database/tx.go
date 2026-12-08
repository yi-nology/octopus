package database

import (
	"context"

	"gorm.io/gorm"

	"github.com/yi-nology/octopus-v2/internal/kernel/transaction"
)

type TxManager struct {
	db *gorm.DB
}

func NewTxManager(db *gorm.DB) *TxManager { return &TxManager{db: db} }

func (m *TxManager) Within(ctx context.Context, fn func(context.Context) error) error {
	return m.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(transaction.WithTx(ctx, tx))
	})
}
