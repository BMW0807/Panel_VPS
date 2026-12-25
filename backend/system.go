package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

// rootOnly checks that nobody but root can change dir, anything in it (install.sh
// builds and runs all of it, and .git holds hooks) or the directories above it.
func rootOnly(root, dir string) error {
	check := func(name string, info fs.FileInfo) error {
		// A link could lead to files that this check never sees.
		if info.Mode()&fs.ModeSymlink != 0 {
			return errors.New(strings.TrimPrefix(name, root) + " jest dowiązaniem, a musi być zwykłym plikiem lub katalogiem")
		}
		writable := info.Mode().Perm()&0o022 != 0
		if info.Sys().(*syscall.Stat_t).Uid != 0 || writable {
			return errors.New(strings.TrimPrefix(name, root) + " może zmienić ktoś inny niż root")
		}
		return nil
	}
	for up := filepath.Dir(dir); ; up = filepath.Dir(up) {
		info, err := os.Lstat(root + up)
		if err != nil {
			return err
		}
		if err := check(root+up, info); err != nil {
			return fmt.Errorf("%w. Przenieś panel do /opt/panel-vps i uruchom tam ./install.sh", err)
		}
		if up == "/" {
			break
		}
	}
	return filepath.WalkDir(root+dir, func(name string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		if err := check(name, info); err != nil {
			return fmt.Errorf("%w. Wykonaj na serwerze: chown -R root:root %s && chmod -R go-w %s", err, dir, dir)
		}
		return nil
	})
}

func startUpdate(w http.ResponseWriter, _ *http.Request) {
	dir, err := installDir()
	if err != nil {
		fail(w, http.StatusConflict, err.Error())
		return
	}
	if err := rootOnly(hostRoot, dir); err != nil {
		fail(w, http.StatusConflict, "Aktualizacja wstrzymana: "+err.Error())
		return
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
