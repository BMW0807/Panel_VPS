package main

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// installDir is the panel's checkout on the host. Its install.sh runs as root, so
// the path comes only from our own docker-compose.yml, never from container
// labels: any image can set those.
func installDir() (string, error) {
	dir := os.Getenv("INSTALL_DIR")
	if !filepath.IsAbs(dir) {
		return "", errors.New("panel nie zna swojego katalogu, uruchom na serwerze ./install.sh")
	}
	return dir, nil
}

type systemState struct {
	Version     string   `json:"version"`
	Changes     []string `json:"changes"` // commits waiting to be installed
	UpdateError string   `json:"updateError"`
}

func systemInfo(w http.ResponseWriter, r *http.Request) {
	s := systemState{Version: env("VERSION", "dev"), Changes: []string{}}
	changes, err := pendingChanges(r.Context(), s.Version)
	if err != nil {
		s.UpdateError = err.Error()
	} else {
		s.Changes = append(s.Changes, changes...)
	}
	writeJSON(w, http.StatusOK, s)
}

func pendingChanges(ctx context.Context, version string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	dir, err := installDir()
	if err != nil {
		return nil, err
	}
	git := func(args ...string) (string, error) {
		args = append([]string{"GIT_TERMINAL_PROMPT=0", "LC_ALL=C", "git", "-C", dir}, args...)
		out, err := hostCommand(ctx, "env", args...).CombinedOutput()
		// Git refuses a checkout owned by someone else. Keep it that way: its owner
		// could otherwise run anything as root through hooks or install.sh.
		if err != nil && strings.Contains(string(out), "dubious ownership") {
			return "", errors.New("katalog panelu musi należeć do roota. Wykonaj na serwerze: chown -R root:root " + dir)
		}
		if err != nil {
			return "", errors.New("git: " + strings.TrimSpace(string(out)))
		}
		return strings.TrimSpace(string(out)), nil
	}
	if _, err := git("fetch", "--quiet"); err != nil {
		return nil, err
	}
	if version == "dev" { // built without the installer
		version = "HEAD"
	}
	out, err := git("log", "--format=%s", version+"..@{upstream}")
	if err != nil || out == "" {
		return nil, err
	}
	return strings.Split(out, "\n"), nil
}

func rootOnly(name string) error {
	info, err := os.Lstat(name)
	if err != nil {
		return err
	}
	if info.Sys().(*syscall.Stat_t).Uid != 0 || info.Mode()&fs.ModeSymlink != 0 || info.Mode().Perm()&0o022 != 0 {
		return errors.New("może zmienić ktoś inny niż root")
	}
	return nil
}

func startUpdate(w http.ResponseWriter, _ *http.Request) {
	dir, err := installDir()
	if err != nil {
		fail(w, http.StatusConflict, err.Error())
		return
	}
	// Whoever can change these files would otherwise run code as root.
	for _, name := range []string{dir, filepath.Join(dir, "install.sh")} {
		if err := rootOnly(hostRoot + name); err != nil {
			fail(w, http.StatusConflict, "Aktualizacja wstrzymana: "+name+" "+err.Error()+". Wykonaj na serwerze: chown -R root:root "+dir+" && chmod -R go-w "+dir)
			return
		}
	}
	if _, err := os.Stat(hostRoot + "/run/systemd/system"); err != nil {
		fail(w, http.StatusConflict, "Aktualizacja z panelu wymaga systemd. Uruchom na serwerze ./install.sh")
		return
	}
	startJob(w, "panel-update", "", hostJob("HOME=/root", "sh", dir+"/install.sh"))
}

// cleanImages removes images no container uses, and the build cache.
func cleanImages(w http.ResponseWriter, r *http.Request) {
	var total int64
	for _, path := range []string{"/images/prune?filters=" + url.QueryEscape(`{"dangling":["false"]}`), "/build/prune"} {
		res, err := dockerDo(r.Context(), "POST", path)
		if err != nil {
			failDocker(w, err)
			return
		}
		var out struct{ SpaceReclaimed int64 }
		err = json.NewDecoder(res.Body).Decode(&out)
		res.Body.Close()
		if err != nil {
			failDocker(w, err)
			return
		}
		total += out.SpaceReclaimed
	}
	writeJSON(w, http.StatusOK, map[string]int64{"reclaimed": total})
}

func reboot(w http.ResponseWriter, r *http.Request) {
	if currentJob().Running {
		fail(w, http.StatusConflict, "Trwa inna operacja. Poczekaj, aż się skończy.")
		return
	}
	if out, err := hostCommand(r.Context(), "systemctl", "reboot").CombinedOutput(); err != nil {
		fail(w, http.StatusInternalServerError, strings.TrimSpace(string(out)))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
