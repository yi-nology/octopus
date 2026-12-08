package wasm

import "fmt"

const (
	errBadArgs  int32 = -1
	errNetwork  int32 = -2
	errSSRF     int32 = -3
	errTimeout  int32 = -4
	errTooLarge int32 = -5
)

type CallError struct {
	Code    string
	Message string
}

func (e *CallError) Error() string { return fmt.Sprintf("bot %s: %s", e.Code, e.Message) }
