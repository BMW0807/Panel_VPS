package main

import (
	"cmp"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

const (
	aptLog           = "/var/log/vps-panel-apt.log"
	aptUnit          = "vps-panel-apt"
	maxSearchResults = 200
)

// Debian package names. The last character may not be "-", because
// `apt-get install foo-` means "remove foo".
var packageName = regexp.MustCompile(`^[a-z0-9][a-z0-9+.-]*[a-z0-9+.]$`)

type pkg struct {
	Name      string `json:"name"`
	Summary   string `json:"summary"`
	Installed string `json:"installed"`
	Available string `json:"available"` // newer version, if any
}

func aptOutput(ctx context.Context, name string, args ...string) (string, error) {
	out, err := hostCommand(ctx, "env", append([]string{"LC_ALL=C", name}, args...)...).Output()
	return string(out), err
}

// parseInstalled reads `dpkg-query` lines: name, version, status, summary.
func parseInstalled(out string) map[string]pkg {
	installed := map[string]pkg{}
	for line := range strings.Lines(out) {
		f := strings.SplitN(strings.TrimSpace(line), "\t", 4)
		if len(f) == 4 && f[2] == "installed" {
			installed[f[0]] = pkg{Name: f[0], Installed: f[1], Summary: f[3]}
		}
	}
	return installed
}

// parseUpgradable reads `apt list --upgradable`: "name/suite version arch [upgradable from: x]".
func parseUpgradable(out string) map[string]string {
	versions := map[string]string{}
	for line := range strings.Lines(out) {
		f := strings.Fields(line)
		if name, _, ok := strings.Cut(line, "/"); ok && len(f) > 3 {
			versions[name] = f[1]
		}
	}
	return versions
}

func listPackages(w http.ResponseWriter, r *http.Request) {
	query := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	if query != "" && !packageName.MatchString(query) {
		fail(w, http.StatusBadRequest, "Wpisz co najmniej 2 znaki: litery, cyfry oraz + . -")
		return
	}
	out, err := aptOutput(r.Context(), "dpkg-query", "-W", "-f", "${Package}\t${Version}\t${db:Status-Status}\t${binary:Summary}\n")
	if err != nil {
		fail(w, http.StatusNotImplemented, "Zarządzanie pakietami działa tylko na Debianie i Ubuntu (brak dpkg na serwerze).")
		return
	}
	installed := parseInstalled(out)
	out, _ = aptOutput(r.Context(), "apt", "list", "--upgradable")
	for name, version := range parseUpgradable(out) {
		if p, ok := installed[name]; ok {
			p.Available = version
			installed[name] = p
		}
	}

	list := []pkg{}
	if query == "" {
		for _, p := range installed {
			list = append(list, p)
		}
		slices.SortFunc(list, func(a, b pkg) int {
			return cmp.Or(-cmp.Compare(btoi(a.Available != ""), btoi(b.Available != "")), cmp.Compare(a.Name, b.Name))
		})
		writeJSON(w, http.StatusOK, list)
		return
	}

	// apt-cache treats the query as a regular expression.
	out, err = aptOutput(r.Context(), "apt-cache", "search", "--", regexp.QuoteMeta(query))
	if err != nil {
		fail(w, http.StatusInternalServerError, "Wyszukiwanie w apt nie powiodło się: "+err.Error())
		return
	}
	for line := range strings.Lines(out) {
		name, summary, _ := strings.Cut(strings.TrimSpace(line), " - ")
		p, ok := installed[name]
		if !ok {
			p = pkg{Name: name, Summary: summary}
		}
		list = append(list, p)
	}
	// Exact name first, then names starting with, containing, then description matches.
	rank := func(p pkg) int {
		return btoi(p.Name != query) + btoi(!strings.HasPrefix(p.Name, query)) + btoi(!strings.Contains(p.Name, query))
	}
	slices.SortFunc(list, func(a, b pkg) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(a.Name, b.Name))
	})
	writeJSON(w, http.StatusOK, list[:min(len(list), maxSearchResults)])
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// packageExists needs an exact match: apt falls back to treating unknown names
// as patterns, which could hit packages the user never chose.
func packageExists(ctx context.Context, name string) bool {
	if !packageName.MatchString(name) {
		return false
	}
	out, _ := aptOutput(ctx, "apt-cache", "pkgnames", "--", name)
	return slices.Contains(strings.Fields(out), name)
}

// previewRemoval lists everything apt would remove together with the package.
func previewRemoval(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !packageExists(r.Context(), name) {
		fail(w, http.StatusNotFound, "Nie ma takiego pakietu.")
		return
	}
	out, err := aptOutput(r.Context(), "apt-get", "-s", "remove", "--", name)
	if err != nil {
		fail(w, http.StatusConflict, "apt nie pozwala usunąć tego pakietu (może być niezbędny dla systemu).")
		return
	}
	removed := []string{}
	for line := range strings.Lines(out) {
		if f := strings.Fields(line); len(f) > 1 && f[0] == "Remv" {
			removed = append(removed, f[1])
		}
	}
	writeJSON(w, http.StatusOK, removed)
}

type aptJob struct {
	Action  string `json:"action"`
	Package string `json:"package"`
	Running bool   `json:"running"`
	Error   string `json:"error"`
}

// shortcut: job state lives in memory, so after a panel restart a still-running
// apt is not shown; persist it if that ever matters (apt's own lock keeps it safe).
var (
	jobMu sync.Mutex
	job   aptJob
)

func currentJob() aptJob {
	jobMu.Lock()
	defer jobMu.Unlock()
	return job
}

func jobStatus(w http.ResponseWriter, _ *http.Request) { writeJSON(w, http.StatusOK, currentJob()) }

func aptArgs(action, name string) ([]string, bool) {
	base := []string{"DEBIAN_FRONTEND=noninteractive", "LC_ALL=C.UTF-8", "apt-get", "-y",
		"-o", "Dpkg::Options::=--force-confdef", "-o", "Dpkg::Options::=--force-confold"}
	switch action {
	case "update":
		return append(base, "update"), true
	case "upgrade-all":
		return append(base, "--with-new-pkgs", "upgrade"), true
	case "install":
		return append(base, "install", "--", name), true
	case "upgrade":
		return append(base, "--only-upgrade", "install", "--", name), true
	case "remove":
		return append(base, "remove", "--", name), true
	}
	return nil, false
}

func startJob(w http.ResponseWriter, r *http.Request) {
	var in struct{ Action, Package string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in) != nil {
		fail(w, http.StatusBadRequest, "Nieprawidłowe żądanie.")
		return
	}
	args, ok := aptArgs(in.Action, in.Package)
	if !ok {
		fail(w, http.StatusBadRequest, "Nieznana akcja.")
		return
	}
	if in.Action == "update" || in.Action == "upgrade-all" {
		in.Package = ""
	} else if !packageExists(r.Context(), in.Package) {
		fail(w, http.StatusNotFound, "Nie ma takiego pakietu. Odśwież listę pakietów.")
		return
	}

	jobMu.Lock()
	defer jobMu.Unlock()
	if job.Running {
		fail(w, http.StatusConflict, "Inna operacja na pakietach jeszcze trwa.")
		return
	}
	logFile, err := os.Create(hostRoot() + aptLog)
	if err != nil {
		fail(w, http.StatusInternalServerError, "Panel musi działać jako root, aby zarządzać pakietami: "+err.Error())
		return
	}
	// The job is not tied to the request: killing dpkg halfway breaks the system.
	cmd := aptCommand(args)
	cmd.Stdout, cmd.Stderr = logFile, logFile
	if err := cmd.Start(); err != nil {
		logFile.Close()
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	job = aptJob{Action: in.Action, Package: in.Package, Running: true}
	go func() {
		err := cmd.Wait()
		logFile.Close()
		jobMu.Lock()
		defer jobMu.Unlock()
		job.Running = false
		if err != nil {
			job.Error = err.Error()
		}
	}()
	writeJSON(w, http.StatusAccepted, job)
}

// aptCommand runs apt in its own systemd unit where possible, so that upgrading
// Docker (which restarts this container) does not kill apt halfway.
func aptCommand(args []string) *exec.Cmd {
	ctx := context.Background()
	if _, err := os.Stat(hostRoot() + "/run/systemd/system"); err != nil {
		return hostCommand(ctx, "env", args...)
	}
	return hostCommand(ctx, "systemd-run", append([]string{"--quiet", "--wait", "--collect",
		"--unit=" + aptUnit, "-p", "StandardOutput=append:" + aptLog, "-p", "StandardError=inherit", "env"}, args...)...)
}

// streamJob replays the current job's log from the start and follows it to the end.
func streamJob(ctx context.Context, conn *websocket.Conn, _ *http.Request) error {
	ctx = conn.CloseRead(ctx)
	f, err := os.Open(hostRoot() + aptLog)
	if err != nil {
		return err
	}
	defer f.Close()
	for {
		// Read the state first: output written before the job ended is then never missed.
		running := currentJob().Running
		if _, err := io.Copy(wsWriter{ctx, conn}, f); err != nil {
			return nil
		}
		if !running {
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(200 * time.Millisecond):
		}
	}
}
