package domain

import kerrors "github.com/yi-nology/octopus/internal/kernel/errors"

// ErrNotFound 回调订阅不存在（或非本人，owner scope 统一语义）。
var ErrNotFound = kerrors.New(kerrors.CodeNotFound, "webhook not found")
