package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"

	"github.com/coder/websocket"
	"github.com/creack/pty"
)

func streamTerminal(ctx context.Context, conn *websocket.Conn, _ *http.Request) error {
	if inContainer {
		// `script` allocates a PTY on the host; ours belongs to the container's
		// devpts, where tmux, screen and gpg cannot find it.
		return runPTY(ctx, conn, "script", "-q", "-c", "su -l", "/dev/null")
	}
	return runPTY(ctx, conn, env("SHELL", "/bin/bash"), "-l")
}

// streamConsole opens a shell in a container, or the Minecraft command console.
func streamConsole(ctx context.Context, conn *websocket.Conn, r *http.Request) error {
	id := r.PathValue("id")
	if !containerID.MatchString(id) {
		return errors.New("nieprawidłowy kontener")
	}
	if r.URL.Query().Has("rcon") {
		return runPTY(ctx, conn, "docker", "exec", "-it", id, "rcon-cli")
	}
	return runPTY(ctx, conn, "docker", "exec", "-it", id, "sh", "-c", "command -v bash >/dev/null && exec bash; exec sh")
}

// runPTY connects a host program to the browser: binary frames carry
// keystrokes, text frames carry resizes.
func runPTY(ctx context.Context, conn *websocket.Conn, name string, args ...string) error {
	conn.SetReadLimit(1 << 20) // the 32 KB default would drop the session on a large paste
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	cmd := hostCommand(ctx, name, args...)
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
