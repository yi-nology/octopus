package httpserver

import (
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/oklog/ulid/v2"
)

func RequestID() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		id := string(c.Request.Header.Peek("X-Request-Id"))
		if id == "" {
			id = ulid.Make().String()
		}
		c.Set("request_id", id)
		c.Response.Header.Set("X-Request-Id", id)
		c.Next(ctx)
	}
}
