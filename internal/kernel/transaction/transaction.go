package transaction

import "context"

type Manager interface {
	Within(ctx context.Context, fn func(ctx context.Context) error) error
}

type txKey struct{}

func WithTx(ctx context.Context, tx any) context.Context {
	return context.WithValue(ctx, txKey{}, tx)
}

func TxFrom(ctx context.Context) (any, bool) {
	v, ok := ctx.Value(txKey{}).(any)
	return v, ok
}
