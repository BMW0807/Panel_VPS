package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log"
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
	hashingWait    = 3 * time.Second
)

type auth struct {
	config
	mu       sync.Mutex // guards everything below except hashing
	state    authState
	window   time.Time
	attempts map[string]int
	// Wrong two-factor codes in this window.
	badLogin, badSettings int
	lastStep              int64         // last two-factor code used
	hashing               chan struct{} // one slot per password check in progress
}

// session is the login behind a request.
type session struct {
	id      string
	expires time.Time
	valid   func() bool // false once it was signed out
}

type sessionKey struct{}

func newAuth(c config) *auth {
	return &auth{config: c, state: c.state, hashing: make(chan struct{}, 2)}
}

// allow counts login attempts per IP in one-minute windows.
func (a *auth) allow(ip string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.tick()
	a.attempts[ip]++
	return a.attempts[ip] <= attemptsPerMin
}

func (a *auth) tick() {
	if time.Since(a.window) > time.Minute {
		a.window, a.attempts, a.badLogin, a.badSettings = time.Now(), map[string]int{}, 0, 0
	}
}

// clientIP identifies the caller for rate limiting. IPv6 is cut to its /64,
// because one customer usually gets the whole range.
func clientIP(r *http.Request) string {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	ip := net.ParseIP(host)
	// Only a local reverse proxy is trusted. It adds the real client last, either
	// to the existing header line or as a new one.
	if fwd := r.Header.Values("X-Forwarded-For"); ip != nil && ip.IsLoopback() && len(fwd) > 0 {
		last := fwd[len(fwd)-1]
		if client := net.ParseIP(strings.TrimSpace(last[strings.LastIndex(last, ",")+1:])); client != nil {
			ip = client
		}
	}
	if ip != nil && ip.To4() == nil {
		ip = ip.Mask(net.CIDRMask(64, 128))
	}
	return ip.String()
}

func (a *auth) login(w http.ResponseWriter, r *http.Request) {
	if !a.allow(clientIP(r)) {
		fail(w, http.StatusTooManyRequests, "Za dużo prób logowania. Odczekaj minutę.")
		return
	}
	var in struct{ Username, Password, Code string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in) != nil {
		fail(w, http.StatusBadRequest, "Nieprawidłowe dane logowania.")
		return
	}
	// Few hashes at a time: caps CPU use and guessing speed across all addresses.
	// The wait is bounded, so a flood cannot build an endless queue.
	select {
	case a.hashing <- struct{}{}:
	case <-r.Context().Done():
		return
	case <-time.After(hashingWait):
		fail(w, http.StatusServiceUnavailable, "Serwer jest przeciążony próbami logowania. Spróbuj ponownie.")
		return
	}
	// Both checks always run, so timing does not reveal a valid username.
	passwordOK := bcrypt.CompareHashAndPassword([]byte(a.passwordHash), []byte(in.Password)) == nil
	<-a.hashing
	userOK := subtle.ConstantTimeCompare([]byte(in.Username), []byte(a.user)) == 1
	if !passwordOK || !userOK {
		log.Printf("nieudane logowanie z %s: zły login lub hasło", clientIP(r))
		fail(w, http.StatusUnauthorized, "Nieprawidłowy login lub hasło.")
		return
	}
	// One snapshot for the check and the token: if the settings change in between,
	// the token is signed with the old key and does not work.
	a.mu.Lock()
	state := a.state
	a.mu.Unlock()
	if state.TOTP != "" {
		err := errors.New("Podaj kod z aplikacji uwierzytelniającej.")
		if in.Code != "" {
			if err = a.useCode(state.TOTP, in.Code, &a.badLogin); err != nil {
				log.Printf("nieudane logowanie z %s: hasło dobre, zły kod 2FA; jeśli to nie Ty, zmień hasło", clientIP(r))
			}
		}
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": err.Error(), "codeNeeded": true})
			return
		}
	}
	log.Printf("zalogowano z %s", clientIP(r))
	a.sendToken(w, state)
}

// sendToken signs a token for the state that was checked, not the current one.
func (a *auth) sendToken(w http.ResponseWriter, state authState) {
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{
		ID:        rand.Text(),
		Subject:   a.user,
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(tokenTTL)),
	}).SignedString(a.signingKey(state))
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

// verify checks a token against the current state, so it notices a sign-out.
func (a *auth) verify(token string) (*jwt.RegisteredClaims, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.verifyLocked(token)
}

func (a *auth) verifyLocked(token string) (*jwt.RegisteredClaims, bool) {
	claims := &jwt.RegisteredClaims{}
	_, err := jwt.ParseWithClaims(token, claims,
		func(*jwt.Token) (any, error) { return a.signingKey(a.state), nil },
		jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired(), jwt.WithSubject(a.user))
	_, revoked := a.state.Revoked[claims.ID]
	return claims, err == nil && !revoked
}

func (a *auth) require(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := bearer(r)
		claims, ok := a.verify(token)
		if !ok {
			fail(w, http.StatusUnauthorized, "Sesja wygasła. Zaloguj się ponownie.")
			return
		}
		http.NewResponseController(w).SetReadDeadline(time.Time{}) // uploads may take long
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), sessionKey{}, session{
			claims.ID, claims.ExpiresAt.Time, func() bool { _, ok := a.verify(token); return ok },
		})))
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
