package domain

import kerrors "github.com/yi-nology/octopus-v2/internal/kernel/errors"

var (
	ErrNotFound      = kerrors.New(kerrors.CodeNotFound, "api key not found")
	ErrInvalidKey    = kerrors.New(kerrors.CodeUnauthenticated, "invalid credential")
	ErrConfigInvalid = kerrors.New(kerrors.CodeInvalidArgument, "invalid api key config")
)
