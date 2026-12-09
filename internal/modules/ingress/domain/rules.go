package domain

// Status 工单/事件状态。
type Status string

const (
	StatusFiring   Status = "firing"
	StatusResolved Status = "resolved"
)

// Event 是 source parser 的输出，也是管线与表达式求值的统一输入。
type Event struct {
	Source          string
	Status          Status
	Severity        string
	Title           string
	Fingerprint     string // source 默认指纹（无 dedup.group_by 时用）
	Labels          map[string]string
	Vars            map[string]string
	DefaultTemplate string // source 内置默认模板
}

// Config 是接入端点的投递配置（config_json 非规则部分）。
type Config struct {
	// Targets 默认（隐式规则）目标通道 public_id 列表。
	Targets []string `json:"targets,omitempty"`
	// DefaultTemplateID 默认模板 public_id（可选；空 = source 内置默认模板）。
	DefaultTemplateID string `json:"default_template_id,omitempty"`
	// SeverityFilter 隐式规则的 severity 白名单（逗号分隔语义按列表处理；空 = 放行）。
	SeverityFilter []string `json:"severity_filter,omitempty"`
	// IgnoreResolved 隐式规则下直接丢弃 resolved 事件（prometheus/zeus/agent 通用）。
	IgnoreResolved bool `json:"ignore_resolved,omitempty"`
	// Rules 声明式路由规则，按声明顺序取首条命中；未命中回退隐式默认规则。
	Rules []Rule `json:"rules,omitempty"`
}

// Rule 与 v1 RoutingRule 同形，ID 全部为 public_id 字段（字符串 ULID）。
type Rule struct {
	Name     string                       `json:"name,omitempty"`
	Match    RuleMatch                    `json:"match,omitempty"`
	Silence  []RuleSilence                `json:"silence,omitempty"`
	Enrich   map[string]map[string]string `json:"enrich,omitempty"`
	Dedup    *RuleDedup                   `json:"dedup,omitempty"`
	Actions  []RuleAction                 `json:"actions"`
	Escalate *RuleEscalate                `json:"escalate,omitempty"`
}

type RuleMatch struct {
	Source   string            `json:"source,omitempty"`
	Severity []string          `json:"severity,omitempty"`
	Status   string            `json:"status,omitempty"`
	Labels   map[string]string `json:"labels,omitempty"`
	Agent    string            `json:"agent,omitempty"`
	Event    string            `json:"event,omitempty"`
	Priority string            `json:"priority,omitempty"`
	Expr     string            `json:"expr,omitempty"`
}

type RuleAction struct {
	If          string   `json:"if,omitempty"`
	Channels    []string `json:"channels,omitempty"`
	Subscribers []string `json:"subscribers,omitempty"` // 订阅人 uid：按偏好解析为通道集合，与 Channels 合并去重
	TemplateID  string   `json:"template_id,omitempty"`
}

type RuleDedup struct {
	GroupBy       []string `json:"group_by,omitempty"`
	WindowSeconds int      `json:"window_seconds"`
}

type RuleSilence struct {
	Match map[string]string `json:"match,omitempty"`
	Expr  string            `json:"expr,omitempty"`
	Until string            `json:"until,omitempty"`
}

type RuleEscalate struct {
	AfterMinutes int      `json:"after_minutes"`
	Channels     []string `json:"channels"`
	MaxRepeats   int      `json:"max_repeats,omitempty"`
	TemplateID   string   `json:"template_id,omitempty"`
}
