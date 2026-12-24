package main

import (
	"context"
	"net/http"
	"time"

	"github.com/coder/websocket"
)

// stream upgrades the request and keeps the connection alive while fn runs.
// An error returned by fn is shown to the client as the close reason.
func (c config) stream(fn func(context.Context, *websocket.Conn, *http.Request) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
			Subprotocols: []string{"panel"}, OriginPatterns: c.origins,
		})
		if err != nil {
			return
		}
		defer conn.CloseNow()
		// An open socket must not outlive the login; without an expiry it closes at once.
		expires, _ := r.Context().Value(expiryKey{}).(time.Time)
		ctx, cancel := context.WithDeadline(r.Context(), expires)
		defer cancel()
		go func() {
			for ctx.Err() == nil {
				select {
				case <-ctx.Done():
				case <-time.After(30 * time.Second):
					pingCtx, done := context.WithTimeout(ctx, 10*time.Second)
					if conn.Ping(pingCtx) != nil {
						cancel()
					}
					done()
				}
			}
		}()
		if err := fn(ctx, conn, r); err != nil {
			conn.Close(websocket.StatusInternalError, truncate(err.Error(), 120))
			return
		}
		conn.Close(websocket.StatusNormalClosure, "")
	}
}

// truncate cuts to max bytes without splitting a UTF-8 character.
func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	for max > 0 && s[max]&0xC0 == 0x80 {
		max--
	}
	return s[:max]
}

func send(ctx context.Context, conn *websocket.Conn, data []byte) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return conn.Write(ctx, websocket.MessageBinary, data)
}

// wsWriter adapts a connection to io.Writer.
type wsWriter struct {
	ctx  context.Context
	conn *websocket.Conn
}

func (w wsWriter) Write(p []byte) (int, error) {
	if err := send(w.ctx, w.conn, p); err != nil {
		return 0, err
	}
	return len(p), nil
}
