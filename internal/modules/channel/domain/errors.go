package domain

import kerrors "github.com/yi-nology/octopus-v2/internal/kernel/errors"

var (
	ErrNotFound      = kerrors.New(kerrors.CodeChannelNotFound, "channel not found")
	ErrNameConflict  = kerrors.New(kerrors.CodeChannelNameConflict, "channel name already exists")
	ErrTypeUnknown   = kerrors.New(kerrors.CodeChannelTypeUnknown, "unknown channel type")
	ErrConfigInvalid = kerrors.New(kerrors.CodeChannelConfigInvalid, "invalid channel config")
	ErrDisabled      = kerrors.New(kerrors.CodeChannelDisabled, "channel is disabled")
)
