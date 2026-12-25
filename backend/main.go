package main

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"
)

type config struct {
	addr, user, passwordHash, publicDir string
	jwtSecret                           []byte
	origins                             []string
	state                               authState
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func loadConfig() (config, error) {
	c := config{
		addr:         env("ADDR", "127.0.0.1:8080"),
		user:         env("ADMIN_USER", "admin"),
		passwordHash: os.Getenv("ADMIN_PASSWORD_HASH"),
		publicDir:    env("PUBLIC_DIR", "../frontend/dist"),
		jwtSecret:    []byte(os.Getenv("JWT_SECRET")),
		origins:      strings.FieldsFunc(os.Getenv("CORS_ORIGINS"), func(r rune) bool { return r == ',' || r == ' ' }),
	}
	if c.passwordHash == "" || len(c.jwtSecret) < 32 {
		return c, errors.New("brak ADMIN_PASSWORD_HASH lub JWT_SECRET (min. 32 znaki) - wygeneruj plik .env poleceniem: vps-panel setup .env")
	}
	var err error
	c.state, err = loadState()
	return c, err
}

func routes(c config) http.Handler {
	auth := newAuth(c)
	api := http.NewServeMux()
	api.HandleFunc("GET /api/containers", listContainers)
	api.HandleFunc("GET /api/containers/stats", containerStats)
	api.HandleFunc("POST /api/containers/{id}/{action}", containerAction)
	api.HandleFunc("DELETE /api/containers/{id}", removeContainer)
	api.HandleFunc("GET /api/packages", listPackages)
	api.HandleFunc("GET /api/packages/{name}/removal", previewRemoval)
	api.HandleFunc("POST /api/packages/job", startPackageJob)
	api.HandleFunc("GET /api/job", jobStatus)
	api.HandleFunc("POST /api/containers", createContainer)
	api.HandleFunc("POST /api/containers/{id}/backup", startBackup)
	api.HandleFunc("POST /api/containers/{id}/command", gameCommand)
	api.HandleFunc("POST /api/containers/{id}/paper", switchToPaper)
	api.HandleFunc("GET /api/containers/{id}/mods", listMods)
	api.HandleFunc("POST /api/containers/{id}/mods", installMod)
	api.HandleFunc("GET /api/containers/{id}/mods/search", searchMods)
	api.HandleFunc("PUT /api/containers/{id}/mods/file", uploadMod)
	api.HandleFunc("DELETE /api/containers/{id}/mods/file/{name}", removeMod)
	api.HandleFunc("GET /api/backups", listBackups)
	api.HandleFunc("DELETE /api/backups/{file}", removeBackup)
	api.HandleFunc("POST /api/backups/{file}/restore", startRestore)
	api.HandleFunc("GET /api/services", listServices)
	api.HandleFunc("POST /api/services/{unit}/{action}", serviceAction)
	api.HandleFunc("GET /api/system", systemInfo)
	api.HandleFunc("GET /api/app/{file}", downloadApp)
	api.HandleFunc("POST /api/system/update", startUpdate)
	api.HandleFunc("POST /api/system/cleanup", cleanImages)
	api.HandleFunc("POST /api/system/reboot", reboot)
	api.HandleFunc("GET /api/2fa", auth.twoFactor)
	api.HandleFunc("POST /api/2fa/secret", auth.newSecret)
	api.HandleFunc("POST /api/2fa/enable", auth.enableTwoFactor)
	api.HandleFunc("POST /api/2fa/disable", auth.disableTwoFactor)
	api.HandleFunc("POST /api/logout", auth.logout)
	api.HandleFunc("POST /api/logout/all", auth.logoutAll)
	api.HandleFunc("GET /ws/metrics", c.stream(streamMetrics))
	api.HandleFunc("GET /ws/containers/{id}/logs", c.stream(streamContainerLogs))
	api.HandleFunc("GET /ws/job", c.stream(streamJob))
	api.HandleFunc("GET /ws/containers/{id}/console", c.stream(streamConsole))
	api.HandleFunc("GET /ws/services/{unit}/logs", c.stream(streamServiceLogs))
	api.HandleFunc("GET /ws/terminal", c.stream(streamTerminal))

	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/login", auth.login)
	mux.Handle("/api/", auth.require(api))
	mux.Handle("/ws/", auth.require(api))
	mux.Handle("/", http.FileServer(http.Dir(c.publicDir)))
	return c.headers(mux)
}

var strangerTimeout = 15 * time.Second

// headers adds security headers and answers CORS preflights.
func (c config) headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Strangers may not hold connections open with unfinished requests; a valid
		// login lifts the limit.
		http.NewResponseController(w).SetReadDeadline(time.Now().Add(strangerTimeout))
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self' data:; connect-src 'self' ws: wss:; frame-ancestors 'none'; base-uri 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Add("Vary", "Origin")
		if origin := r.Header.Get("Origin"); origin != "" && slices.Contains(c.origins, origin) {
			h.Set("Access-Control-Allow-Origin", origin)
			h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// readJSON decodes a small request body, or answers with an error.
func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	body := http.NewResponseController(w)
	body.SetReadDeadline(time.Now().Add(strangerTimeout))
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(v)
	body.SetReadDeadline(time.Time{}) // a passed deadline would cancel a slow task
	if err != nil {
		fail(w, http.StatusBadRequest, "Nieprawidłowe żądanie.")
		return false
	}
	return true
}

func fail(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func main() {
	if len(os.Args) == 3 && os.Args[1] == "setup" {
		if err := setup(os.Args[2]); err != nil {
			log.Fatal(err)
		}
		return
	}
	c, err := loadConfig()
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("panel nasłuchuje na %s", c.addr)
	server := &http.Server{Addr: c.addr, Handler: routes(c), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	log.Fatal(server.ListenAndServe())
}
