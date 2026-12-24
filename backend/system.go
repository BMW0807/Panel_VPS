package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// installDir finds the panel's checkout on the host: Docker Compose records it
// on the panel's own container.
func installDir(ctx context.Context) (string, error) {
	var list []struct{ Labels map[string]string }
	if err := dockerGet(ctx, "/containers/json?filters="+url.QueryEscape(`{"label":["vps-panel=true"]}`), &list); err != nil {
		return "", err
	}
	for _, c := range list {
		if dir := c.Labels["com.docker.compose.project.working_dir"]; dir != "" {
			return dir, nil
		}
	}
	return "", errors.New("panel nie został uruchomiony przez docker compose, zaktualizuj go ręcznie")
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
	dir, err := installDir(ctx)
	if err != nil {
		return nil, err
	}
	git := func(args ...string) (string, error) {
		// The checkout may belong to another user, which git refuses by default.
		args = append([]string{"GIT_TERMINAL_PROMPT=0", "git", "-c", "safe.directory=" + dir, "-C", dir}, args...)
		out, err := hostCommand(ctx, "env", args...).CombinedOutput()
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

func startUpdate(w http.ResponseWriter, r *http.Request) {
	dir, err := installDir(r.Context())
	if err != nil {
		fail(w, http.StatusConflict, err.Error())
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
