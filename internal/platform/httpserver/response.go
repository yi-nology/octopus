package httpserver

import (
	stderrors "errors"

	"github.com/cloudwego/hertz/pkg/app"

	kerrors "github.com/yi-nology/octopus-v2/internal/kernel/errors"
)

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
	c.JSON(kerrors.HTTPStatus(e.Code), envelope{
		Error:     &errorBody{Code: string(e.Code), Message: e.Message, Details: e.Details},
		RequestID: requestID(c),
	})
}

func requestID(c *app.RequestContext) string {
	if v, ok := c.Get("request_id"); ok {
		return v.(string)
	}
	return ""
}
