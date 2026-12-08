package wasm

import "context"

// instantiateHostModule is replaced by the real host import module in the next task.
func (h *Host) instantiateHostModule(_ context.Context) error { return nil }