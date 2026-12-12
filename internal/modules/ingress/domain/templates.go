package domain

// DefaultEventTemplate 通用事件默认渲染（generic 源与 ntfy/Slack 方言共用）。
const DefaultEventTemplate = `{{.title}}
{{- if .message}}

{{.message}}
{{- end}}
{{- if .severity}}

级别: {{.severity}}
{{- end}}`
