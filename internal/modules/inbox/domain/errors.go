package domain

import kerrors "github.com/yi-nology/octopus-v2/internal/kernel/errors"

var (
	ErrNotFound      = kerrors.New(kerrors.CodeNotFound, "inbox item not found")
	ErrNameConflict  = kerrors.New(kerrors.CodeConflict, "digest config name already exists")
	ErrConfigInvalid = kerrors.New(kerrors.CodeInvalidArgument, "invalid digest config")
)
