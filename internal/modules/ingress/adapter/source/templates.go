package source

// 内置默认模板（与 v1 文案对齐）。
const DefaultPrometheusTemplate = `{{if eq .status "firing"}}🔴 告警触发{{else}}✅ 告警恢复{{end}} {{.title}}

状态: {{.status}}
告警数: {{.alertCount}} (触发: {{.firingCount}}, 恢复: {{.resolvedCount}})
{{- if .severity}}
级别: {{.severity}}
{{- end}}
{{- if .summary}}
摘要: {{.summary}}
{{- end}}
{{- if .description}}
描述: {{.description}}
{{- end}}

{{.alertDetails}}
{{- if .generatorURL}}
源: {{.generatorURL}}
{{- end}}
{{- if .externalURL}}
管理: {{.externalURL}}
{{- end}}`

const DefaultZeusTemplate = `{{if eq .event "task_trigger_failed"}}⚠️ {{.title}}{{else}}🔴 {{.title}}{{end}}
{{- if .error}}

错误: {{.error}}
{{- end}}
{{- if .taskCron}}
调度: {{.taskCron}}
{{- end}}
{{- if .httpStatus}}
HTTP 状态: {{.httpStatus}}
{{- end}}
{{- if .durationMs}}
耗时: {{.durationMs}}ms
{{- end}}
{{- if .consecutiveFailures}}
连续失败: {{.consecutiveFailures}} 次
{{- end}}
{{- if .taskUrl}}
任务地址: {{.taskUrl}}
{{- end}}`

const DefaultAgentTemplate = `{{.title}}
{{- if .message}}

{{.message}}
{{- end}}
{{- if .projectId}}
项目: {{.project}}
{{- end}}
{{- if .branch}}
分支: {{.branch}}
{{- end}}
{{- if .sessionId}}
会话: {{.sessionId}}
{{- end}}`
