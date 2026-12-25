package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

func testServer(t *testing.T) (http.Handler, config) {
	hash, err := bcrypt.GenerateFromPassword([]byte("correct horse"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	hostRoot = t.TempDir() // two-factor settings are saved there
	t.Cleanup(func() { hostRoot = "" })
	c := config{user: "admin", passwordHash: string(hash), jwtSecret: bytes.Repeat([]byte("k"), 32),
		publicDir: t.TempDir(), origins: []string{"tauri://localhost"}}
	return routes(c), c
}

func call(h http.Handler, method, path, body string, header ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	for i := 0; i < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestLogin(t *testing.T) {
	h, _ := testServer(t)
	if w := call(h, "POST", "/api/login", `{"username":"admin","password":"correct horse"}`); w.Code != 200 || !strings.Contains(w.Body.String(), "token") {
		t.Fatal("valid login rejected", w.Code)
	}
	if w := call(h, "POST", "/api/login", `{"username":"root","password":"correct horse"}`); w.Code != 401 {
		t.Fatal("wrong user accepted", w.Code)
	}
	for range attemptsPerMin {
		call(h, "POST", "/api/login", `{"username":"admin","password":"x"}`)
	}
	if w := call(h, "POST", "/api/login", `{"username":"admin","password":"correct horse"}`); w.Code != 429 {
		t.Fatal("no rate limit", w.Code)
	}
}

func TestEveryRouteNeedsValidToken(t *testing.T) {
	h, c := testServer(t)
	sign := func(m jwt.SigningMethod, key any, subject string, expires time.Duration) string {
		s, err := jwt.NewWithClaims(m, jwt.RegisteredClaims{Subject: subject, ExpiresAt: jwt.NewNumericDate(time.Now().Add(expires))}).SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	bad := map[string]string{
		"empty":     "",
		"expired":   sign(jwt.SigningMethodHS256, c.signingKey(c.state), "admin", -time.Minute),
		"alg none":  sign(jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, "admin", time.Hour),
		"other key": sign(jwt.SigningMethodHS256, []byte("other"), "admin", time.Hour),
		"other sub": sign(jwt.SigningMethodHS256, c.signingKey(c.state), "eve", time.Hour),
	}
	for name, token := range bad {
		for _, path := range []string{"/api/containers", "/api/packages", "/api/job", "/api/system", "/api/backups", "/ws/terminal", "/ws/metrics"} {
			if w := call(h, "GET", path, "", "Authorization", "Bearer "+token, "Sec-WebSocket-Protocol", "panel, "+token); w.Code != 401 {
				t.Errorf("%s token on %s: got %d", name, path, w.Code)
			}
		}
	}
	good := sign(jwt.SigningMethodHS256, c.signingKey(c.state), "admin", time.Hour)
	if w := call(h, "GET", "/api/job", "", "Sec-WebSocket-Protocol", "panel, "+good); w.Code != 200 {
		t.Error("valid token rejected", w.Code)
	}
}

func TestCORS(t *testing.T) {
	h, _ := testServer(t)
	if got := call(h, "OPTIONS", "/api/containers", "", "Origin", "tauri://localhost").Header().Get("Access-Control-Allow-Origin"); got != "tauri://localhost" {
		t.Error("allowed origin refused:", got)
	}
	if got := call(h, "OPTIONS", "/api/containers", "", "Origin", "https://evil.example").Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Error("unknown origin allowed:", got)
	}
}

func TestClientIP(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("X-Forwarded-For", "1.1.1.1, 9.9.9.9")
	r.RemoteAddr = "5.5.5.5:1"
	if got := clientIP(r); got != "5.5.5.5" {
		t.Error("forged header trusted:", got)
	}
	r.RemoteAddr = "127.0.0.1:1"
	if got := clientIP(r); got != "9.9.9.9" {
		t.Error("proxy header ignored:", got)
	}
	r.Header.Add("X-Forwarded-For", "8.8.8.8") // HAProxy adds a separate line
	if got := clientIP(r); got != "8.8.8.8" {
		t.Error("forged first header line trusted:", got)
	}
	r.RemoteAddr = "[2001:db8:1:2:aaaa::1]:1"
	if got := clientIP(r); got != "2001:db8:1:2::" {
		t.Error("IPv6 not grouped by /64:", got)
	}
}

func TestPackageName(t *testing.T) {
	for _, ok := range []string{"nginx", "g++", "libstdc++6", "python3.12", "7zip"} {
		if !packageName.MatchString(ok) {
			t.Error("rejected", ok)
		}
	}
	for _, bad := range []string{"", "-y", "--purge", "nginx-", "a;id", "a b", "$(id)", "a\nb", "nginx\n", "../x", "a*", "nginx/stable", "nginx=1"} {
		if packageName.MatchString(bad) {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestParseApt(t *testing.T) {
	in := parseInstalled("bash\t5.2\tinstalled\tGNU shell\nold\t1\tconfig-files\tgone\n")
	if len(in) != 1 || in["bash"].Installed != "5.2" {
		t.Error(in)
	}
	up := parseUpgradable("Listing...\nbash/stable 5.3 amd64 [upgradable from: 5.2]\n")
	if len(up) != 1 || up["bash"] != "5.3" {
		t.Error(up)
	}
}

func TestDemux(t *testing.T) {
	var in, out bytes.Buffer
	for _, s := range []string{"hello ", "world\n"} {
		binary.Write(&in, binary.BigEndian, []uint32{1 << 24, uint32(len(s))})
		in.WriteString(s)
	}
	if err := demux(&out, &in); err != nil || out.String() != "hello world\n" {
		t.Error(err, out.String())
	}
	if err := demux(io.Discard, strings.NewReader("\x01\x00\x00\x00\x00\x00\x00\x05ab")); err == nil {
		t.Error("cut-off frame accepted")
	}
}

func TestTruncateKeepsUTF8(t *testing.T) {
	if got := truncate("aż", 2); got != "a" {
		t.Errorf("%q", got)
	}
}

func TestSocketClosesWhenTokenExpires(t *testing.T) {
	h, c := testServer(t)
	srv := httptest.NewServer(h)
	defer srv.Close()
	token, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{Subject: "admin",
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(4 * time.Second))}).SignedString(c.signingKey(c.state))
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, srv.URL+"/ws/metrics", &websocket.DialOptions{Subprotocols: []string{"panel", token}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	if _, _, err := conn.Read(ctx); err != nil {
		t.Fatal("no metrics before expiry:", err)
	}
	for err == nil {
		_, _, err = conn.Read(ctx)
	}
	if ctx.Err() != nil {
		t.Error("socket outlived its token")
	}
}

func TestLoginWaitIsBounded(t *testing.T) {
	_, c := testServer(t)
	a := newAuth(c)
	for range cap(a.hashing) {
		a.hashing <- struct{}{}
	}
	login := http.HandlerFunc(a.login)
	if w := call(login, "POST", "/api/login", `{"username":"admin","password":"correct horse"}`); w.Code != 503 {
		t.Error("login did not give up on a full queue:", w.Code)
	}
	<-a.hashing
	if w := call(login, "POST", "/api/login", `{"username":"admin","password":"correct horse"}`); w.Code != 200 {
		t.Error("login failed with a free slot:", w.Code)
	}
}

func TestParsePort(t *testing.T) {
	got, err := parsePorts([]string{"8080:80", "127.0.0.1:19140-19141:19140-19141/udp"})
	if err != nil || len(got) != 3 || got["80/tcp"][0] != (portBinding{"", "8080"}) || got["19141/udp"][0] != (portBinding{"127.0.0.1", "19141"}) {
		t.Error(got, err)
	}
	for _, bad := range []string{"80", "a:b", "70000:80", "80:0", "10-12:10-11", "12-10:12-10", "80:80/sctp", "1.2.3.400:80:80"} {
		if _, err := parsePorts([]string{bad}); err == nil {
			t.Error("accepted", bad)
		}
	}
}

func TestInputPatterns(t *testing.T) {
	for _, c := range []struct {
		re   *regexp.Regexp
		good []string
		bad  []string
	}{
		{imageName, []string{"nginx", "itzg/minecraft-server:latest", "ghcr.io/a/b:1", "localhost:5000/x"}, []string{"", "-v", "a b", "a?x=1", "a&b", "../x"}},
		{containerName, []string{"web", "my_app-1"}, []string{"", "a", "-x", "a/b", "a b"}},
		{serviceUnit, []string{"ssh.service", "getty@tty1.service"}, []string{"ssh", "-x.service", "a b.service", "a/b.service", "x.service\n"}},
		{backupFile, []string{"mc_20261224-181500.tar.gz"}, []string{"../mc_20261224-181500.tar.gz", "mc.tar.gz", "a/b_20261224-181500.tar.gz"}},
	} {
		for _, s := range c.good {
			if !c.re.MatchString(s) {
				t.Errorf("%v rejected %q", c.re, s)
			}
		}
		for _, s := range c.bad {
			if c.re.MatchString(s) {
				t.Errorf("%v accepted %q", c.re, s)
			}
		}
	}
}

func TestParseServices(t *testing.T) {
	got := parseServices("ssh.service loaded active running OpenBSD Secure Shell server\nx.service not-found inactive dead x.service\n", "ssh.service enabled enabled\ncron.service disabled enabled\n")
	if len(got) != 1 || got[0] != (service{"ssh.service", "OpenBSD Secure Shell server", "active", "running", "enabled"}) {
		t.Errorf("%+v", got)
	}
}
