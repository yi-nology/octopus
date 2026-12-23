package mysql

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus/internal/modules/inbox/domain"
	"github.com/yi-nology/octopus/internal/platform/database"
	"github.com/yi-nology/octopus/internal/testkit"
)

// 先 SQL Limit 再 Go 筛 Due 会被前 N 条未到期配置饿死后续到期配置。
func TestDueConfigsDoesNotStarveBehindNotDue(t *testing.T) {
	db := testkit.NewSQLite(t)
	require.NoError(t, database.Migrate(db, Migrations()))
	repo := NewDigestConfigRepository(db)
	now := time.Now().UTC()
	old := now.Add(-48 * time.Hour)

	for i := 0; i < 3; i++ {
		c := &domain.DigestConfig{
			PublicID: fmt.Sprintf("01J%03d", i), OwnerID: "u1", Name: fmt.Sprintf("notdue-%d", i),
			ChannelID: "01JC", WindowHours: 24, Enabled: true,
			LastDigestAt: &now, CreatedAt: old.Add(time.Duration(i) * time.Minute), UpdatedAt: old,
		}
		require.NoError(t, repo.Create(context.Background(), c))
	}
	dueAt := now.Add(-48 * time.Hour)
	due := &domain.DigestConfig{
		PublicID: "01JDUE", OwnerID: "u1", Name: "due", ChannelID: "01JC",
		WindowHours: 1, Enabled: true, LastDigestAt: &dueAt,
		CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(t, repo.Create(context.Background(), due))

	got, err := repo.DueConfigs(context.Background(), now, 1)
	require.NoError(t, err)
	require.Len(t, got, 1)
	require.Equal(t, "due", got[0].Name)
}
