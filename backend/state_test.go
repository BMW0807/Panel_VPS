package main

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestTOTPMatchesRFC6238(t *testing.T) {
	for unix, want := range map[int64]string{59: "287082", 1111111109: "081804", 20000000000: "353130"} {
		if got := totpCode([]byte("12345678901234567890"), unix/30); got != want {
			t.Error(unix, got)
		}
	}
}

func signIn(h http.Handler, extra string) (int, string, bool) {
	w := call(h, "POST", "/api/login", `{"username":"admin","password":"correct horse"`+extra+`}`)
	var out struct {
		Token      string
		CodeNeeded bool
	}
	json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out.Token, out.CodeNeeded
}

func TestTwoFactorLogin(t *testing.T) {
	h, c := testServer(t)
	auth := func(token string) []string { return []string{"Authorization", "Bearer " + token} }
	_, first, _ := signIn(h, "")
	_, other, _ := signIn(h, "")
	var made struct{ Secret, Token string }
	json.Unmarshal(call(h, "POST", "/api/2fa/secret", "", auth(first)...).Body.Bytes(), &made)
	key, err := totpEncoding.DecodeString(made.Secret)
	if err != nil {
		t.Fatal(err)
	}
	step := time.Now().Unix() / totpPeriod
	code := func(offset int64) string { return totpCode(key, step+offset) }

	if w := call(h, "POST", "/api/2fa/enable", `{"secret":"`+made.Secret+`","code":"abc"}`, auth(first)...); w.Code != 403 {
		t.Fatal("enabled without a valid code", w.Code)
	}
	w := call(h, "POST", "/api/2fa/enable", `{"secret":"`+made.Secret+`","code":"`+code(-1)+`"}`, auth(first)...)
	json.Unmarshal(w.Body.Bytes(), &made)
	if w.Code != 200 || made.Token == "" {
		t.Fatal(w.Code, w.Body)
	}
	for name, token := range map[string]string{"own old": first, "other device": other} {
		if w := call(h, "GET", "/api/job", "", auth(token)...); w.Code != 401 {
			t.Error(name, "session survived turning 2FA on")
		}
	}
	if w := call(h, "GET", "/api/job", "", auth(made.Token)...); w.Code != 200 {
		t.Error("the new token does not work", w.Code)
	}

	// The setting must survive a restart of the panel. This also resets the rate limit.
	if c.state, err = loadState(); err != nil {
		t.Fatal(err)
	}
	h = routes(c)
	if status, token, needed := signIn(h, ""); status != 401 || token != "" || !needed {
		t.Error("no code asked for", status)
	}
	if status, token, _ := signIn(h, `,"code":"`+code(0)+`"`); status != 200 || token == "" {
		t.Error("valid code refused", status)
	}
	if status, _, _ := signIn(h, `,"code":"`+code(0)+`"`); status != 401 {
		t.Error("code accepted twice", status)
	}
	if info, err := os.Stat(hostRoot + stateFile); err != nil || info.Mode().Perm() != 0o600 {
		t.Error(info, err)
	}

	// Guessing is limited even when every guess comes from another address.
	a := newAuth(c)
	for range badCodesPerMin {
		if err := a.useCode(made.Secret, "x", &a.badLogin); err != errBadCode {
			t.Error(err)
		}
	}
	if err := a.useCode(made.Secret, code(1), &a.badLogin); err != errTooManyCodes {
		t.Error("guessing is not limited:", err)
	}

	if err := a.useCode(made.Secret, code(1), &a.badSettings); err != nil {
		t.Error("guessing at login blocks the signed-in owner:", err)
	}

	// A login overtaken by a change of settings must not end up signed in.
	before := a.state
	ended := httptest.NewRequest("POST", "/", nil)
	ended.Header.Set("Authorization", "Bearer "+first)
	if _, err := a.change(ended, func(*authState) error { return nil }); err != errStale {
		t.Error("an ended session changed the settings:", err)
	}
	a.state.Sessions = "new"
	rec := httptest.NewRecorder()
	a.sendToken(rec, before)
	var late struct{ Token string }
	json.Unmarshal(rec.Body.Bytes(), &late)
	if _, ok := a.verify(late.Token); ok || late.Token == "" {
		t.Error("token for outdated settings accepted")
	}

	// Turning 2FA off must not bring back sessions from before it was on.
	w = call(h, "POST", "/api/2fa/disable", `{"code":"`+code(1)+`"}`, auth(made.Token)...)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	for _, token := range []string{first, other, made.Token} {
		if w := call(h, "GET", "/api/job", "", auth(token)...); w.Code != 401 {
			t.Error("an ended session works again", w.Code)
		}
	}

	os.WriteFile(hostRoot+stateFile, []byte("{"), 0o600)
	if _, err := loadState(); err == nil {
		t.Error("a damaged file silently turns 2FA off")
	}
}

func TestSignOut(t *testing.T) {
	sessionCheck = 50 * time.Millisecond
	defer func() { sessionCheck = 15 * time.Second }()
	h, c := testServer(t)
	srv := httptest.NewServer(h)
	defer srv.Close()
	_, one, _ := signIn(h, "")
	_, two, _ := signIn(h, "")
	works := func(token string) bool {
		return call(h, "GET", "/api/job", "", "Authorization", "Bearer "+token).Code == 200
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, srv.URL+"/ws/metrics", &websocket.DialOptions{Subprotocols: []string{"panel", one}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	call(h, "POST", "/api/logout", "", "Authorization", "Bearer "+one)
	if works(one) || !works(two) {
		t.Error("sign-out must end exactly one session")
	}
	for err == nil {
		_, _, err = conn.Read(ctx)
	}
	if ctx.Err() != nil {
		t.Error("open socket survived the sign-out")
	}
	call(h, "POST", "/api/logout/all", "", "Authorization", "Bearer "+two)
	if works(two) {
		t.Error("session survived signing everyone out")
	}
	_, three, _ := signIn(h, "")
	c.state, _ = loadState()
	c.passwordHash = "another"
	if call(routes(c), "GET", "/api/job", "", "Authorization", "Bearer "+three).Code != 401 {
		t.Error("session survived a password change")
	}
}

func TestStrangersCannotHoldConnections(t *testing.T) {
	strangerTimeout = 200 * time.Millisecond
	defer func() { strangerTimeout = 15 * time.Second }()
	h, _ := testServer(t)
	srv := httptest.NewServer(h)
	defer srv.Close()
	_, token, _ := signIn(h, "")
	send := func(head string) string {
		conn, err := net.Dial("tcp", srv.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		io.WriteString(conn, head+"Host: x\r\nContent-Length: 40\r\n\r\n{")
		time.Sleep(500 * time.Millisecond)
		io.WriteString(conn, strings.Repeat(" ", 38)+"}") // the rest, too late for strangers
		conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		b := make([]byte, 12)
		io.ReadFull(conn, b)
		return string(b)
	}
	if got := send("POST /api/login HTTP/1.1\r\n"); got != "HTTP/1.1 400" {
		t.Errorf("unfinished login was waited for: %q", got)
	}
	// A slow signed-in upload is read to the end: only the action is unknown.
	if got := send("POST /api/packages/job HTTP/1.1\r\nAuthorization: Bearer " + token + "\r\n"); got != "HTTP/1.1 400" {
		t.Errorf("%q", got)
	}
}

func TestMinecraftVersionFromLogs(t *testing.T) {
	_, data := gameServer(t, "minecraft-java", nil, nil)
	root, err := os.OpenRoot(data)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	for line, want := range map[string]string{
		"[12:00:00] [Server thread/INFO]: Starting minecraft server version 1.21.4":                                       "1.21.4",
		"[12:00:00 INFO]: Starting minecraft server version 26.4.1":                                                       "26.4.1",
		"[24Dec2026 12:00:00.123] [Server thread/INFO] [net.minecraft.server/]: Starting minecraft server version 1.20.1": "1.20.1",
		"[12:00:00] [Server thread/INFO]: <Eve> Starting minecraft server version 1.8.8":                                  "",
		"[12:00:00] [Server thread/INFO]: [Eve] Starting minecraft server version 1.8.8":                                  "",
		"[12:00:00] [Server thread/INFO]: [Not Secure] <Eve> ]: Starting minecraft server version 1.8.8":                  "",
	} {
		os.WriteFile(data+"/logs/latest.log", []byte(line+"\n"), 0o644)
		if got := minecraftVersion(root); got != want {
			t.Errorf("%q: %q", line, got)
		}
	}
	os.WriteFile(data+"/logs/latest.log", nil, 0o644)
	// After midnight: the start is in an older log, and only the newest start counts.
	for name, version := range map[string]string{"2026-12-20-1": "1.20", "2026-12-24-9": "1.20.6", "2026-12-24-10": "1.21.4", "2026-12-25-1": ""} {
		f, _ := os.Create(data + "/logs/" + name + ".log.gz")
		z := gzip.NewWriter(f)
		if version != "" {
			io.WriteString(z, "[12:00:00] [Server thread/INFO]: Starting minecraft server version "+version+"\n")
		}
		z.Close()
		f.Close()
		age := map[string]int{"2026-12-20-1": 5, "2026-12-24-9": 3, "2026-12-24-10": 2, "2026-12-25-1": 1}[name]
		when := time.Now().Add(-time.Duration(age) * time.Hour)
		os.Chtimes(f.Name(), when, when)
	}
	if got := minecraftVersion(root); got != "1.21.4" {
		t.Errorf("rotated logs: %q", got)
	}
}

func TestUpdateNeedsRootOwnedFiles(t *testing.T) {
	hostRoot = t.TempDir()
	defer func() { hostRoot = "" }()
	t.Setenv("INSTALL_DIR", "/opt/panel")
	os.MkdirAll(hostRoot+"/opt/panel", 0o777)
	os.Chmod(hostRoot+"/opt/panel", 0o777)
	os.MkdirAll(hostRoot+"/run/systemd/system", 0o755)
	os.WriteFile(hostRoot+"/opt/panel/install.sh", nil, 0o755)
	if w := call(http.HandlerFunc(startUpdate), "POST", "/", ""); w.Code != 409 || !strings.Contains(w.Body.String(), "root") {
		t.Error(w.Code, w.Body)
	}
	if err := rootOnly("", "/proc/sys/vm"); err != nil {
		t.Error(err) // root-owned on any Linux
	}
	if err := rootOnly("", "/proc/mounts"); err == nil || !strings.Contains(err.Error(), "dowiązaniem") {
		t.Error("link accepted:", err) // /proc/mounts is a root-owned link
	}
	if err := rootOnly("", "/proc/self/net"); err == nil || !strings.Contains(err.Error(), "/proc/self jest dowiązaniem") {
		t.Error("link above accepted:", err)
	}

}
