package migrations

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// MySQL 8 不允许 TEXT/BLOB/JSON 列带 DEFAULT（Error 1101）——AutoMigrate 生成的
// DDL 会直接失败。SQLite 本地测试发现不了，用静态守卫钉住所有 model.go：
// 任何 type:(text|mediumtext|longtext|json|blob) 字段都不得带 default: 标签。
func TestNoDefaultOnTextJSONBlobColumns(t *testing.T) {
	banned := regexp.MustCompile(`type:(text|mediumtext|longtext|tinytext|json|blob|longblob)[^"` + "`" + `]*default:`)
	files, err := filepath.Glob("../internal/modules/*/adapter/mysql/model.go")
	require.NoError(t, err)
	require.NotEmpty(t, files)
	for _, f := range files {
		raw, err := os.ReadFile(f)
		require.NoError(t, err)
		for i, line := range strings.Split(string(raw), "\n") {
			if banned.MatchString(line) {
				t.Errorf("%s:%d: TEXT/JSON/BLOB column with default tag (MySQL 8 rejects): %s", f, i+1, strings.TrimSpace(line))
			}
		}
	}
}
