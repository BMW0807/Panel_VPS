package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// stateFile is on the host, so it survives updates. Deleting it over SSH and
// restarting the panel turns two-factor login off: the way back after losing a phone.
const stateFile = "/etc/vps-panel/auth.json"

type authState struct {
	TOTP     string           `json:"totp"`     // base32 secret; empty when two-factor login is off
	Sessions string           `json:"sessions"` // replaced to sign everyone out
	Revoked  map[string]int64 `json:"revoked"`  // token id: expiry of a token signed out early
}

// loadState fails on a damaged file: ignoring it would switch two-factor login off.
func loadState() (authState, error) {
	var s authState
	b, err := os.ReadFile(hostRoot + stateFile)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &s)
	}
	if err != nil {
		return s, fmt.Errorf("%s: %w", stateFile, err)
	}
	return s, nil
}

func (s authState) save() error {
	name := hostRoot + stateFile
	if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(name), "auth-*") // mode 0600
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), name)
}

// signingKey changes with the password, the two-factor secret and Sessions, so
// changing any of them ends every existing session.
func (c config) signingKey(s authState) []byte {
	mac := hmac.New(sha256.New, c.jwtSecret)
	fmt.Fprintf(mac, "%s\x00%s\x00%s", c.passwordHash, s.TOTP, s.Sessions)
	return mac.Sum(nil)
}

// change saves a modified state and then starts using it.
func (a *auth) change(fn func(*authState)) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	next := a.state
	next.Revoked = map[string]int64{}
	maps.Copy(next.Revoked, a.state.Revoked)
	maps.DeleteFunc(next.Revoked, func(_ string, expires int64) bool { return expires < time.Now().Unix() })
	fn(&next)
	if err := next.save(); err != nil {
		return err
	}
	a.state = next
	return nil
}

var totpEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

const totpPeriod = 30

// totpCode is RFC 6238 with the settings every authenticator app supports.
func totpCode(key []byte, step int64) string {
	mac := hmac.New(sha1.New, key)
	binary.Write(mac, binary.BigEndian, step)
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 15
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(sum[offset:])&0x7fffffff)%1_000_000)
}

var (
	errBadCode      = errors.New("Nieprawidłowy kod. Sprawdź, czy telefon i serwer mają dobrą godzinę, i wpisz nowy kod.")
	errTooManyCodes = errors.New("Za dużo błędnych kodów. Odczekaj minutę.")
)

// useCode accepts each code once. Wrong codes are limited across all addresses:
// six digits are few enough to guess from many at the same time.
func (a *auth) useCode(secret, code string) error {
	key, err := totpEncoding.DecodeString(secret)
	if err != nil || len(key) != 20 {
		return errBadCode
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.tick()
	if a.badCodes >= attemptsPerMin {
		return errTooManyCodes
	}
	code = strings.ReplaceAll(code, " ", "")
	now := time.Now().Unix() / totpPeriod
	for step := now - 1; step <= now+1; step++ { // clocks may differ a little
		if step > a.lastStep && hmac.Equal([]byte(totpCode(key, step)), []byte(code)) {
			a.lastStep = step
			return nil
		}
	}
	a.badCodes++
	return errBadCode
}

func (a *auth) twoFactor(w http.ResponseWriter, _ *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]bool{"enabled": a.state.TOTP != ""})
}

// newSecret only proposes a secret; enableTwoFactor saves it once a code proves
// that the authenticator app has it.
func (a *auth) newSecret(w http.ResponseWriter, _ *http.Request) {
	key := make([]byte, 20)
	rand.Read(key)
	writeJSON(w, http.StatusOK, map[string]string{"secret": totpEncoding.EncodeToString(key), "user": a.user})
}

func (a *auth) enableTwoFactor(w http.ResponseWriter, r *http.Request) {
	a.setTwoFactor(w, r, false)
}

func (a *auth) disableTwoFactor(w http.ResponseWriter, r *http.Request) {
	a.setTwoFactor(w, r, true)
}

// setTwoFactor ends all sessions, and answers with a new token for this one.
func (a *auth) setTwoFactor(w http.ResponseWriter, r *http.Request, enabled bool) {
	var in struct{ Secret, Code string }
	if !readJSON(w, r, &in) {
		return
	}
	a.mu.Lock()
	current := a.state.TOTP
	a.mu.Unlock()
	if (current != "") != enabled {
		fail(w, http.StatusConflict, "To ustawienie zmieniło się w międzyczasie. Odśwież stronę.")
		return
	}
	next := in.Secret
	if enabled {
		in.Secret, next = current, ""
	}
	if err := a.useCode(in.Secret, in.Code); err != nil {
		fail(w, http.StatusForbidden, err.Error())
		return
	}
	if err := a.change(func(s *authState) { s.TOTP = next }); err != nil {
		fail(w, http.StatusInternalServerError, "Nie udało się zapisać ustawienia: "+err.Error())
		return
	}
	a.sendToken(w)
}

func (a *auth) logout(w http.ResponseWriter, r *http.Request) {
	s := r.Context().Value(sessionKey{}).(session)
	if err := a.change(func(state *authState) { state.Revoked[s.id] = s.expires.Unix() }); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *auth) logoutAll(w http.ResponseWriter, _ *http.Request) {
	if err := a.change(func(s *authState) { s.Sessions = rand.Text() }); err != nil {
		fail(w, http.StatusInternalServerError, "Nie udało się wylogować urządzeń: "+err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
