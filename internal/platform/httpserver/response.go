package httpserver

import (
	stderrors "errors"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/oekit/logx"

	kerrors "github.com/yi-nology/octopus/internal/kernel/errors"
)

var log = logx.Delegating("httpserver")

type envelope struct {
	Data      any        `json:"data"`
	Error     *errorBody `json:"error"`
	RequestID string     `json:"request_id"`
}

type errorBody struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details,omitempty"`
}

func OK(c *app.RequestContext, data any) {
	c.JSON(200, envelope{Data: data, RequestID: requestID(c)})
}

func Created(c *app.RequestContext, data any) {
	c.JSON(201, envelope{Data: data, RequestID: requestID(c)})
}

func Accepted(c *app.RequestContext, data any) {
	c.JSON(202, envelope{Data: data, RequestID: requestID(c)})
}

func Fail(c *app.RequestContext, err error) {
	var e *kerrors.Error
	if !stderrors.As(err, &e) {
		e = kerrors.New(kerrors.CodeInternal, "internal error")
	}
	status := kerrors.HTTPStatus(e.Code)
	if status >= 500 {
		// 5xx 必须落服务端日志（客户端只看到脱敏包络）；route 用 FullPath 模板，
		// 避免把 ingest/task 的 URL token 原文写进日志。
		route := c.FullPath()
		if route == "" {
			route = "(unmatched)"
		}
		log.Error("http request failed", "status", status, "code", string(e.Code),
			"method", string(c.Method()), "route", route, "request_id", requestID(c), logx.ErrKey, err)
	}
	c.JSON(status, envelope{
		Error:     &errorBody{Code: string(e.Code), Message: e.Message, Details: e.Details},
		RequestID: requestID(c),
	})
}

func requestID(c *app.RequestContext) string {
	if v, ok := c.Get("request_id"); ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}
