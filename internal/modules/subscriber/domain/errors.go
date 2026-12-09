package domain

import kerrors "github.com/yi-nology/octopus-v2/internal/kernel/errors"

var (
	ErrNotFound      = kerrors.New(kerrors.CodeNotFound, "subscriber not found")
	ErrConfigInvalid = kerrors.New(kerrors.CodeInvalidArgument, "invalid subscriber preference")
)
