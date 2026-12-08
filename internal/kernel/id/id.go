package id

import "github.com/oklog/ulid/v2"

type Generator interface{ New() string }

type ULID struct{}

func NewULID() *ULID { return &ULID{} }

func (*ULID) New() string { return ulid.Make().String() }
