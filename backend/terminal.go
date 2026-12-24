package main

import (
	"context"
	"encoding/json"
	"net/http"
	"os"

	"github.com/coder/websocket"
	"github.com/creack/pty"
)

// streamTerminal: binary frames carry keystrokes, text frames carry resizes.
func streamTerminal(ctx context.Context, conn *websocket.Conn, _ *http.Request) error {
	conn.SetReadLimit(1 << 20) // the 32 KB default would drop the session on a large paste
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	cmd := hostCommand(ctx, env("SHELL", "/bin/bash"), "-l")
	if inContainer {
		// `script` allocates a PTY on the host; ours belongs to the container's
		// devpts, where tmux, screen and gpg cannot find it.
		cmd = hostCommand(ctx, "script", "-q", "-c", "su -l", "/dev/null")
	}
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")
	// The shell must not inherit the panel's secrets.
	cmd.Env = append(cmd.Env, "JWT_SECRET=", "ADMIN_PASSWORD_HASH=")
	tty, err := pty.Start(cmd)
	if err != nil {
		return err
	}
	defer cmd.Wait()
	defer cancel()
	defer tty.Close()

	go func() {
		defer tty.Close()
		for {
			kind, data, err := conn.Read(ctx)
			if err != nil {
				cancel()
				return
			}
			if kind == websocket.MessageBinary {
				tty.Write(data)
				continue
			}
			var size struct{ Cols, Rows uint16 }
			if json.Unmarshal(data, &size) == nil && size.Cols > 0 && size.Rows > 0 {
				pty.Setsize(tty, &pty.Winsize{Cols: size.Cols, Rows: size.Rows})
			}
		}
	}()

	buf := make([]byte, 32*1024)
	for {
		n, err := tty.Read(buf)
		if n > 0 {
			if send(ctx, conn, buf[:n]) != nil {
				return nil
			}
		}
		if err != nil { // EIO: the shell has exited
			return nil
		}
	}
}
