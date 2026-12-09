package botplugin

// SMTPRequest/SMTPResponse 与 HTTPDo 同层的邮件出站抽象：
// wasip1 构建走 host import（net/smtp 在 host 侧执行），native 构建走 net/smtp（测试用）。
type SMTPRequest struct {
	Host     string
	Port     int
	Username string
	Password string
	From     string
	To       []string
	Subject  string
	Body     string
	// HTML true 时 Content-Type: text/html；否则 text/plain
	HTML bool
	// UseTLS 隐式 TLS（465）；false 时明文连接 + 服务端支持则升级 STARTTLS
	UseTLS bool
}

type SMTPResponse struct {
	Status int
	Body   string
}
