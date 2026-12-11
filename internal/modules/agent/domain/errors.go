package domain

import kerrors "github.com/yi-nology/octopus/internal/kernel/errors"

var (
	ErrNotFound      = kerrors.New(kerrors.CodeNotFound, "session not found")
	ErrInvalidAction = kerrors.New(kerrors.CodeInvalidArgument, "invalid action (approve|deny|done)")
)
