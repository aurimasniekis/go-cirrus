package app

import (
	"context"
	"errors"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aurimasniekis/go-cirrus/internal/agentapi"
	"github.com/aurimasniekis/go-cirrus/internal/store"
)

const (
	// streamRecheck is how often an open stream checks its session, token or
	// MCP client again.
	streamRecheck = 30 * time.Second
	// recheckTimeout bounds one check: one that hangs ends the stream like one
	// that fails.
	recheckTimeout = 10 * time.Second
)

// endListenWithClient ends an MCP subscription, which stays open, when its
// token or client does. The SDK then answers it as a completed one. Every other
// method answers and is done: a running tool call finishes and is answered.
func (a *App) endListenWithClient(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		c, ok := agentapi.ClientFrom(ctx)
		if method != "subscriptions/listen" || !ok {
			return next(ctx, method, req)
		}
		ctx, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		defer func() { cancel(); <-done }()
		go func() {
			defer close(done)
			defer cancel()
			tick := time.NewTicker(a.recheck)
			defer tick.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-tick.C:
				}
				check, stop := context.WithTimeout(ctx, recheckTimeout)
				err := a.Clients.StillValid(check, c)
				stop()
				if err != nil {
					if ctx.Err() == nil && !errors.Is(err, store.ErrAccessEnded) {
						a.log.WarnContext(ctx, "cannot check the client of an MCP subscription: it ends", "error", err)
					}
					return
				}
			}
		}()
		return next(ctx, method, req)
	}
}
