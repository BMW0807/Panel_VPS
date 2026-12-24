package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
	"golang.org/x/term"
)

const (
	tokenTTL       = 12 * time.Hour
	attemptsPerMin = 5
)

type auth struct {
	config
	mu       sync.Mutex
	window   time.Time
	attempts map[string]int
}

func newAuth(c config) *auth { return &auth{config: c} }

// allow counts login attempts per IP in one-minute windows.
func (a *auth) allow(ip string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if time.Since(a.window) > time.Minute {
		a.window, a.attempts = time.Now(), map[string]int{}
	}
	a.attempts[ip]++
	return a.attempts[ip] <= attemptsPerMin
}

func clientIP(r *http.Request) string {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	// Only a local reverse proxy is trusted; it appends the real client last.
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" {
			return strings.TrimSpace(fwd[strings.LastIndex(fwd, ",")+1:])
		}
	}
	return host
}

func (a *auth) login(w http.ResponseWriter, r *http.Request) {
	if !a.allow(clientIP(r)) {
		fail(w, http.StatusTooManyRequests, "Za dużo prób logowania. Odczekaj minutę.")
		return
	}
	var in struct{ Username, Password string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in) != nil {
		fail(w, http.StatusBadRequest, "Nieprawidłowe dane logowania.")
		return
	}
	// Both checks always run, so timing does not reveal a valid username.
	passwordOK := bcrypt.CompareHashAndPassword([]byte(a.passwordHash), []byte(in.Password)) == nil
	userOK := subtle.ConstantTimeCompare([]byte(in.Username), []byte(a.user)) == 1
	if !passwordOK || !userOK {
		fail(w, http.StatusUnauthorized, "Nieprawidłowy login lub hasło.")
		return
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{
		Subject:   a.user,
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(tokenTTL)),
	}).SignedString(a.jwtSecret)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"token": token})
}

// bearer reads the token from Authorization, or from the WebSocket subprotocol
// list ("panel, <token>") because browsers cannot set headers on WebSockets.
func bearer(r *http.Request) string {
	if t, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
		return t
	}
	_, t, _ := strings.Cut(r.Header.Get("Sec-WebSocket-Protocol"), ",")
	return strings.TrimSpace(t)
}

func (a *auth) require(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, err := jwt.ParseWithClaims(bearer(r), &jwt.RegisteredClaims{},
			func(*jwt.Token) (any, error) { return a.jwtSecret, nil },
			jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired(), jwt.WithSubject(a.user))
		if err != nil {
			fail(w, http.StatusUnauthorized, "Sesja wygasła. Zaloguj się ponownie.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// setup asks for a password and writes a ready-to-use .env file.
func setup(path string) error {
	// O_EXCL: never overwrite an existing configuration.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	content, err := askEnv()
	if err != nil {
		os.Remove(path)
		return err
	}
	if _, err := f.WriteString(content); err != nil {
		return err
	}
	fmt.Println("Zapisano", path)
	return nil
}

func askEnv() (string, error) {
	fmt.Print("Hasło administratora (min. 12 znaków): ")
	password, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Println()
	if err != nil {
		return "", err
	}
	if len([]rune(string(password))) < 12 {
		return "", errors.New("hasło musi mieć co najmniej 12 znaków")
	}
	hash, err := bcrypt.GenerateFromPassword(password, 12)
	if err != nil {
		return "", err
	}
	// Single quotes keep Docker Compose from expanding the $ signs in the hash.
	return fmt.Sprintf(`ADDR=127.0.0.1:8080
ADMIN_USER=admin
ADMIN_PASSWORD_HASH='%s'
JWT_SECRET=%s
CORS_ORIGINS=tauri://localhost,http://tauri.localhost,https://tauri.localhost
DOMAIN=
`, hash, rand.Text()+rand.Text()), nil
}
