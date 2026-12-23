// Package domain 媒体附件：上传即入库（BLOB），随 owner scope 管理。
package domain

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	kerrors "github.com/yi-nology/octopus/internal/kernel/errors"
)

// MaxSize 单附件上限。投递时以 base64 塞进 payload JSON，guest HTTP 出站
// 请求体上限 8MiB → 原始文件 5MiB（base64 ≈ 6.7MiB）留足余量。
const MaxSize = 5 << 20

// ErrNotFound 附件不存在（或非本人，owner scope 统一语义）。
var ErrNotFound = kerrors.New(kerrors.CodeNotFound, "media not found")

// Asset 一条媒体附件（字节存 media_assets.data 列）。
type Asset struct {
	ID          uint64
	PublicID    string
	OwnerID     string
	Filename    string
	ContentType string
	Size        int
	Data        []byte
	CreatedAt   time.Time
}

// ValidateUpload 上传校验：非空、大小、文件名清洗、头部字段长度/换行护栏。
func ValidateUpload(filename, contentType string, size int) error {
	if strings.TrimSpace(filename) == "" {
		return kerrors.New(kerrors.CodeInvalidArgument, "filename is required")
	}
	if len([]rune(filename)) > 255 {
		return kerrors.New(kerrors.CodeInvalidArgument, "filename too long (max 255 chars)")
	}
	if size <= 0 {
		return kerrors.New(kerrors.CodeInvalidArgument, "empty file")
	}
	if size > MaxSize {
		return kerrors.Wrap(kerrors.CodeInvalidArgument,
			fmt.Sprintf("file too large: %d > %d", size, MaxSize), nil)
	}
	if filepath.Base(filename) != filename || filename == "." || filename == ".." {
		return kerrors.New(kerrors.CodeInvalidArgument, "invalid filename")
	}
	if len(contentType) > 128 || strings.ContainsAny(contentType, "\r\n") {
		return kerrors.New(kerrors.CodeInvalidArgument, "invalid content type")
	}
	return nil
}
