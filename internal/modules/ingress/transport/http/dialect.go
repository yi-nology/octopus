package http

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/cloudwego/hertz/pkg/app"

	kerrors "github.com/yi-nology/octopus/internal/kernel/errors"
	"github.com/yi-nology/octopus/internal/modules/ingress/domain"
	"github.com/yi-nology/octopus/internal/platform/httpserver"
)

// 方言入站：让既有生态的客户端零改造指向 octopus。
//   - ntfy   PUT/POST /api/v1/ingest-ntfy/<token>   （base-url + topic=token 即 ntfy 客户端）
//   - Slack  POST     /api/v1/ingest-slack/<token>  （Incoming Webhook URL 直接替换）
// 翻译为统一 Event 后走 HandleEvent（与 /api/v1/ingest/:token 完全同一条管线）。

// beginIngest 免身份入口的公共前置：按 token 限速 + 体长校验。
// ok=false 时响应已写出。
func (h *Handler) beginIngest(c *app.RequestContext) (token string, ok bool) {
	token = c.Param("token")
	if h.limiter != nil {
		if wait, allowed := h.limiter.AllowWithRetryAfter(token, 0); !allowed {
			c.Header("Retry-After", strconv.Itoa(wait))
			httpserver.Fail(c, kerrors.New(kerrors.CodeRateLimited, "ingest rate limited"))
			return "", false
		}
	}
	if len(c.Request.Body()) > 4<<20 {
		httpserver.Fail(c, kerrors.New(kerrors.CodeInvalidArgument, "request body too large"))
		return "", false
	}
	return token, true
}

// serveDialect 方言入口统一骨架：先限速 + 体长校验（拒载早于 JSON 解析，
// 避免被限流的请求仍消耗翻译 CPU），再翻译并走统一管线。
func (h *Handler) serveDialect(ctx context.Context, c *app.RequestContext, translate func() (domain.Event, error)) {
	token, ok := h.beginIngest(c)
	if !ok {
		return
	}
	ev, err := translate()
	if err != nil {
		httpserver.Fail(c, kerrors.Wrap(kerrors.CodeInvalidArgument, err.Error(), err))
		return
	}
	res, err := h.app.HandleEvent(ctx, token, c.Query("template_id"), ev)
	if err != nil {
		httpserver.Fail(c, err)
		return
	}
	httpserver.Accepted(c, res)
}

// ingestNtfy ntfy 发布协议方言（客户端把 base-url 配成本路径前缀、topic 配成 token）。
func (h *Handler) ingestNtfy(ctx context.Context, c *app.RequestContext) {
	h.serveDialect(ctx, c, func() (domain.Event, error) { return translateNtfy(c) })
}

// ingestSlack Slack Incoming Webhook 方言（{"text": ...}，兼容 blocks 纯文本抽取）。
func (h *Handler) ingestSlack(ctx context.Context, c *app.RequestContext) {
	h.serveDialect(ctx, c, func() (domain.Event, error) { return translateSlack(c) })
}

// ntfyAction JSON 发布体里的动作（http/view 两类）。
type ntfyAction struct {
	Type    string            `json:"type"`
	Label   string            `json:"label"`
	URL     string            `json:"url"`
	Method  string            `json:"method"`
	Body    string            `json:"body"`
	Headers map[string]string `json:"headers"`
	Clear   bool              `json:"clear"`
}

// translateNtfy 头（Title/X-Title、Priority/X-Priority、Tags/X-Tags、Click）+
// 纯文本体；Content-Type 为 JSON 时按 ntfy JSON 发布格式解析（头作回退）。
func translateNtfy(c *app.RequestContext) (domain.Event, error) {
	title := headerAny(c, "X-Title", "Title")
	priority := headerAny(c, "X-Priority", "Priority")
	tagsRaw := headerAny(c, "X-Tags", "Tags")
	click := headerAny(c, "X-Click", "Click")
	message := string(c.Request.Body())
	status := domain.StatusFiring
	var actions []ntfyAction

	if strings.Contains(strings.ToLower(string(c.GetHeader("Content-Type"))), "json") {
		var p struct {
			Title    string       `json:"title"`
			Message  string       `json:"message"`
			Priority any          `json:"priority"` // ntfy 允许数字或字符串
			Tags     any          `json:"tags"`
			Click    string       `json:"click"`
			Status   string       `json:"status"` // 扩展：resolved/ok 关闭恢复语义
			Actions  []ntfyAction `json:"actions"`
		}
		if err := json.Unmarshal(c.Request.Body(), &p); err != nil {
			return domain.Event{}, fmt.Errorf("invalid ntfy json payload: %w", err)
		}
		if p.Title != "" {
			title = p.Title
		}
		if p.Message != "" {
			message = p.Message
		}
		if p.Priority != nil {
			priority = anyToString(p.Priority)
		}
		if ts := anyToString(p.Tags); ts != "" {
			tagsRaw = ts
		}
		if p.Click != "" {
			click = p.Click
		}
		switch strings.ToLower(p.Status) {
		case "resolved", "ok", "success", "closed":
			status = domain.StatusResolved
		}
		actions = p.Actions
	}

	message = strings.TrimSpace(message)
	if message == "" {
		return domain.Event{}, fmt.Errorf("ntfy message is empty")
	}
	if title == "" {
		title = firstLineOf(message)
	}
	title = truncateTitle(title)
	// Actions：渲染进正文（纯文本通道可点/可复制），同时整段 JSON 透进 vars 供模板使用
	varsActions := ""
	if len(actions) > 0 {
		rendered := make([]ntfyAction, 0, len(actions))
		var sb strings.Builder
		sb.WriteString("\n\n🔔 Actions:")
		for _, a := range actions {
			if a.Type != "" && a.Type != "http" && a.Type != "view" {
				continue
			}
			rendered = append(rendered, a)
			label := a.Label
			if label == "" {
				label = a.URL
			}
			method := strings.ToUpper(a.Method)
			if a.Type == "view" || method == "" {
				method = "GET"
			}
			line := fmt.Sprintf("- %s %s %s", method, label, a.URL)
			if a.Body != "" {
				line += " (body: " + a.Body + ")"
			}
			sb.WriteString("\n" + line)
		}
		if len(rendered) > 0 {
			message += sb.String()
			if raw, err := json.Marshal(rendered); err == nil {
				varsActions = string(raw)
			}
		}
	}
	tags := splitTags(tagsRaw)
	severity := ntfySeverity(priority, tags)
	if status == domain.StatusResolved {
		severity = ""
	}

	labels := map[string]string{}
	if priority != "" {
		labels["ntfy_priority"] = priority
	}
	if tagsRaw != "" {
		labels["tags"] = tagsRaw
	}
	vars := map[string]string{
		"title": title, "message": message, "status": string(status),
	}
	if severity != "" {
		vars["severity"] = severity
	}
	if priority != "" {
		vars["priority"] = priority
	}
	if tagsRaw != "" {
		vars["tags"] = tagsRaw
	}
	if click != "" {
		vars["click"] = click
	}
	if varsActions != "" {
		vars["actions"] = varsActions
	}

	return domain.Event{
		Source: "ntfy", Status: status, Severity: severity, Title: title,
		Labels: labels, Vars: vars,
		// Fingerprint 留空 → HandleEvent 按 title/message/labels 兜底
		DefaultTemplate: domain.DefaultEventTemplate,
	}, nil
}

// translateSlack Incoming Webhook 载荷 {"text","username","channel"}；
// 仅有 blocks 时抽取其中的纯文本。
func translateSlack(c *app.RequestContext) (domain.Event, error) {
	var p struct {
		Text     string `json:"text"`
		Username string `json:"username"`
		Channel  string `json:"channel"`
		Blocks   []struct {
			Type string `json:"type"`
			Text *struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"text"`
		} `json:"blocks"`
		// attachments 老形态（Grafana/大量遗留工具）：text → blocks → attachments 抽取链
		Attachments []struct {
			Text     string `json:"text"`
			Fallback string `json:"fallback"`
			Title    string `json:"title"`
		} `json:"attachments"`
	}
	if err := json.Unmarshal(c.Request.Body(), &p); err != nil {
		return domain.Event{}, fmt.Errorf("invalid slack webhook payload: %w", err)
	}
	if strings.TrimSpace(p.Text) == "" {
		// blocks-only 载荷：拼接文本块
		var b strings.Builder
		for _, blk := range p.Blocks {
			if blk.Text != nil && blk.Text.Text != "" {
				if b.Len() > 0 {
					b.WriteString("\n")
				}
				b.WriteString(blk.Text.Text)
			}
		}
		p.Text = b.String()
	}
	if strings.TrimSpace(p.Text) == "" {
		// attachments-only 载荷：text 优先，fallback/title 兜底
		var b strings.Builder
		for _, att := range p.Attachments {
			txt := att.Text
			if strings.TrimSpace(txt) == "" {
				txt = att.Fallback
			}
			if att.Title != "" && !strings.Contains(txt, att.Title) {
				txt = att.Title + "\n" + txt
			}
			if strings.TrimSpace(txt) != "" {
				if b.Len() > 0 {
					b.WriteString("\n")
				}
				b.WriteString(txt)
			}
		}
		p.Text = b.String()
	}
	p.Text = strings.TrimSpace(p.Text)
	if p.Text == "" {
		return domain.Event{}, fmt.Errorf("slack message text is empty")
	}
	title := strings.TrimSpace(p.Username)
	if title == "" {
		title = "Slack"
	}
	title = truncateTitle(title)
	labels := map[string]string{}
	vars := map[string]string{
		"title": title, "message": p.Text,
		"status": string(domain.StatusFiring), "severity": "info",
	}
	if p.Channel != "" {
		labels["channel"] = p.Channel
		vars["channel"] = p.Channel
	}
	if p.Username != "" {
		vars["username"] = p.Username
	}
	return domain.Event{
		Source: "slack", Status: domain.StatusFiring, Severity: "info", Title: title,
		Labels: labels, Vars: vars,
		DefaultTemplate: domain.DefaultEventTemplate,
	}, nil
}

// ntfySeverity priority 5..1 → critical/warning/info；tags 关键词可覆盖。
func ntfySeverity(priority string, tags []string) string {
	severity := "info"
	switch priority {
	case "5", "max", "urgent":
		severity = "critical"
	case "4", "high":
		severity = "warning"
	}
	for _, t := range tags {
		switch strings.ToLower(strings.TrimSpace(t)) {
		case "rotating_light", "fire", "critical", "boom":
			return "critical"
		case "warning", "yellow_circle":
			severity = "warning"
		}
	}
	return severity
}

func splitTags(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ' ' })
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func headerAny(c *app.RequestContext, names ...string) string {
	for _, n := range names {
		if v := strings.TrimSpace(string(c.GetHeader(n))); v != "" {
			return v
		}
	}
	return ""
}

func anyToString(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case float64:
		if t == float64(int64(t)) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	case []any:
		parts := make([]string, 0, len(t))
		for _, e := range t {
			parts = append(parts, anyToString(e))
		}
		return strings.Join(parts, ",")
	default:
		return fmt.Sprint(t)
	}
}

func firstLineOf(s string) string {
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		return strings.TrimSpace(s[:i])
	}
	return strings.TrimSpace(s)
}

// truncateTitle 方言标题统一按 rune 截断到 200（与 generic 同口径，防超长标题写库/展示爆版）。
func truncateTitle(s string) string {
	if runes := []rune(s); len(runes) > 200 {
		return string(runes[:200])
	}
	return s
}

// ---- 国产三件套入站方言（载荷形状与其出站 webhook 完全一致，工具零改造） ----

func (h *Handler) ingestDingtalk(ctx context.Context, c *app.RequestContext) {
	h.serveRobot(ctx, c, "dingtalk")
}
func (h *Handler) ingestWecom(ctx context.Context, c *app.RequestContext) {
	h.serveRobot(ctx, c, "wecom")
}
func (h *Handler) ingestFeishu(ctx context.Context, c *app.RequestContext) {
	h.serveRobot(ctx, c, "feishu")
}

func (h *Handler) serveRobot(ctx context.Context, c *app.RequestContext, source string) {
	h.serveDialect(ctx, c, func() (domain.Event, error) { return translateRobot(c, source) })
}

// translateRobot 钉钉/企微/飞书三种自定义机器人载荷 → 统一 Event。
// 已知 msgtype 抽正文；未知类型整包 JSON 作为 message（不丢内容）。
func translateRobot(c *app.RequestContext, source string) (domain.Event, error) {
	raw := c.Request.Body()
	if len(raw) == 0 {
		return domain.Event{}, fmt.Errorf("empty payload")
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return domain.Event{}, fmt.Errorf("invalid %s payload: %w", source, err)
	}

	msgType := anyToString(m["msgtype"])
	if msgType == "" {
		msgType = anyToString(m["msg_type"]) // 飞书用 msg_type
	}
	title, message := "", ""
	switch source {
	case "dingtalk":
		switch msgType {
		case "text":
			message = nestedString(m, "text", "content")
		case "markdown":
			title = nestedString(m, "markdown", "title")
			message = nestedString(m, "markdown", "text")
		}
	case "wecom":
		switch msgType {
		case "text":
			message = nestedString(m, "text", "content")
		case "markdown":
			message = nestedString(m, "markdown", "content")
		}
	case "feishu":
		switch msgType {
		case "text":
			message = nestedString(m, "content", "text")
		case "post":
			// post 富文本：content.post.title + 递归拼接 text 节点
			title = nestedString(m, "content", "post", "title")
			message = flattenFeishuPost(m["content"])
		}
	}
	if strings.TrimSpace(message) == "" {
		// 未知 msgType（interactive/post/actionCard…）：整包透传为正文
		message = string(raw)
	}
	title = strings.TrimSpace(title)
	if title == "" {
		title = firstLineOf(message)
	}
	if title == "" {
		title = source
	}
	title = truncateTitle(title)

	labels := map[string]string{"robot": source}
	if msgType != "" {
		labels["msg_type"] = msgType
	}
	vars := map[string]string{
		"title": title, "message": message,
		"status": string(domain.StatusFiring), "severity": "info",
		"msg_type": msgType,
	}
	return domain.Event{
		Source: source, Status: domain.StatusFiring, Severity: "info", Title: title,
		Labels: labels, Vars: vars,
		DefaultTemplate: domain.DefaultEventTemplate,
	}, nil
}

// flattenFeishuPost 递归拼接飞书 post 富文本里的所有 text 节点（保留换行结构，
// 链接/emoji 等 tag 的 text 字段一并提取，不丢内容）。
func flattenFeishuPost(v any) string {
	var b strings.Builder
	var walk func(x any)
	walk = func(x any) {
		switch t := x.(type) {
		case map[string]any:
			if txt, ok := t["text"].(string); ok {
				if b.Len() > 0 {
					b.WriteString(" ")
				}
				b.WriteString(txt)
				return
			}
			for _, key := range []string{"post", "content", "elements"} {
				if child, ok := t[key]; ok {
					walk(child)
				}
			}
		case []any:
			for _, item := range t {
				walk(item)
			}
		}
	}
	walk(v)
	return strings.TrimSpace(b.String())
}

func nestedString(m map[string]any, keys ...string) string {
	cur := any(m)
	for _, k := range keys {
		obj, ok := cur.(map[string]any)
		if !ok {
			return ""
		}
		cur = obj[k]
	}
	if s, ok := cur.(string); ok {
		return s
	}
	return ""
}
