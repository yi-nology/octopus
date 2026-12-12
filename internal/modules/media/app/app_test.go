package app

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus/internal/kernel/clock"
	"github.com/yi-nology/octopus/internal/kernel/id"
	"github.com/yi-nology/octopus/internal/kernel/pagination"
	mediamysql "github.com/yi-nology/octopus/internal/modules/media/adapter/mysql"
	"github.com/yi-nology/octopus/internal/modules/media/domain"
	"github.com/yi-nology/octopus/internal/platform/database"
	"github.com/yi-nology/octopus/internal/testkit"
)

func newApp(t *testing.T) *App {
	t.Helper()
	db := testkit.NewSQLite(t)
	require.NoError(t, database.Migrate(db, mediamysql.Migrations()))
	return New(mediamysql.NewRepository(db), id.NewULID(), clock.System{})
}

func TestUploadResolveListDelete(t *testing.T) {
	a := newApp(t)
	ctx := context.Background()

	dto, err := a.Upload(ctx, "u1", "pic.png", "image/png", []byte("img-bytes"))
	require.NoError(t, err)
	require.Equal(t, len("img-bytes"), dto.Size)
	require.Equal(t, "pic.png", dto.Filename)

	// 读取 + base64 解析（投递侧）
	asset, err := a.Get(ctx, "u1", dto.ID)
	require.NoError(t, err)
	require.Equal(t, []byte("img-bytes"), asset.Data)
	b64, name, ctype, err := a.ResolveBase64(ctx, "u1", dto.ID)
	require.NoError(t, err)
	require.Equal(t, base64.StdEncoding.EncodeToString([]byte("img-bytes")), b64)
	require.Equal(t, "pic.png", name)
	require.Equal(t, "image/png", ctype)

	// owner scope：他人不可见
	_, err = a.Get(ctx, "u2", dto.ID)
	require.ErrorIs(t, err, domain.ErrNotFound)
	_, _, _, err = a.ResolveBase64(ctx, "u2", dto.ID)
	require.ErrorIs(t, err, domain.ErrNotFound)

	// 列表不带 data 大列
	list, err := a.List(ctx, "u1", false, pagination.New(1, 20))
	require.NoError(t, err)
	require.Equal(t, int64(1), list.Pagination.Total)
	require.Equal(t, dto.ID, list.Items[0].ID)

	// 删除 → 404
	require.NoError(t, a.Delete(ctx, "u1", dto.ID))
	_, err = a.Get(ctx, "u1", dto.ID)
	require.ErrorIs(t, err, domain.ErrNotFound)
}

func TestUploadValidation(t *testing.T) {
	a := newApp(t)
	ctx := context.Background()

	// 超限（5MiB+1）
	_, err := a.Upload(ctx, "u1", "big.bin", "application/octet-stream", make([]byte, domain.MaxSize+1))
	require.Error(t, err)

	// 空文件 / 空文件名 / 路径穿越
	_, err = a.Upload(ctx, "u1", "a.bin", "application/octet-stream", nil)
	require.Error(t, err)
	_, err = a.Upload(ctx, "u1", "", "application/octet-stream", []byte("x"))
	require.Error(t, err)
	_, err = a.Upload(ctx, "u1", "../evil.png", "image/png", []byte("x"))
	require.Error(t, err)

	// 缺 content-type 自动兜底
	dto, err := a.Upload(ctx, "u1", "a.bin", "", []byte("x"))
	require.NoError(t, err)
	require.Equal(t, "application/octet-stream", dto.ContentType)
}

func TestErrorMessages(t *testing.T) {
	require.True(t, strings.Contains(domain.ErrNotFound.Error(), "media"))
}
