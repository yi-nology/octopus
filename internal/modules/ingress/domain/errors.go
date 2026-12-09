package domain

import kerrors "github.com/yi-nology/octopus-v2/internal/kernel/errors"

var (
	ErrNotFound       = kerrors.New(kerrors.CodeNotFound, "ingest not found")
	ErrTokenConflict  = kerrors.New(kerrors.CodeConflict, "ingest token already exists")
	ErrTicketNotFound = kerrors.New(kerrors.CodeNotFound, "ticket not found")
	ErrSourceUnknown  = kerrors.New(kerrors.CodeInvalidArgument, "unknown ingest source")
	ErrConfigInvalid  = kerrors.New(kerrors.CodeInvalidArgument, "invalid ingest config")
)
