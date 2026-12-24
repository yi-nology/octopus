// Package domain 媒体附件：上传即入库（BLOB），随 owner scope 管理。
package domain

import (
	"fmt"
	"mime"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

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

// NormalizeContentType 空白归一化为 octet-stream；非空值必须是合法 MIME 且无头部注入。
func NormalizeContentType(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "application/octet-stream", nil
	}
	if len(raw) > 128 || strings.ContainsAny(raw, "\r\n\x00") {
		return "", kerrors.New(kerrors.CodeInvalidArgument, "invalid content type")
	}
	if _, _, err := mime.ParseMediaType(raw); err != nil {
		return "", kerrors.New(kerrors.CodeInvalidArgument, "invalid content type")
	}
	return raw, nil
}

func hasControlChar(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

// ValidateUpload 上传校验：非空、大小、文件名清洗、头部字段长度/换行护栏。
func ValidateUpload(filename, contentType string, size int) error {
	filename = strings.TrimSpace(filename)
	if filename == "" {
		return kerrors.New(kerrors.CodeInvalidArgument, "filename is required")
	}
	if utf8.RuneCountInString(filename) > 255 {
		return kerrors.New(kerrors.CodeInvalidArgument, "filename too long (max 255 chars)")
	}
	if size <= 0 {
		return kerrors.New(kerrors.CodeInvalidArgument, "empty file")
	}
	if size > MaxSize {
		return kerrors.Wrap(kerrors.CodeInvalidArgument,
			fmt.Sprintf("file too large: %d > %d", size, MaxSize), nil)
	}
	if filepath.Base(filename) != filename || filename == "." || filename == ".." ||
		strings.ContainsAny(filename, `\/`) || hasControlChar(filename) {
		return kerrors.New(kerrors.CodeInvalidArgument, "invalid filename")
	}
	if _, err := NormalizeContentType(contentType); err != nil {
		return err
	}
	return nil
}
