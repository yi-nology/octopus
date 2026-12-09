// Package web 内嵌前端构建产物（frontend/ → web/dist，vite outDir）。
// dist 不入库（.gitignore 仅保留 .gitkeep），构建顺序：pnpm build → go build。
package web

import "embed"

//go:embed all:dist
var Dist embed.FS
