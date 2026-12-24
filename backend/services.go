package main

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/coder/websocket"
)

var serviceUnit = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9@:._\\-]*\.service$`)

type service struct {
	Unit        string `json:"unit"`
	Description string `json:"description"`
	Active      string `json:"active"` // active, inactive, failed…
	Sub         string `json:"sub"`    // running, exited, dead…
	Startup     string `json:"startup"`
}

// parseServices joins `systemctl list-units` (unit, load, active, sub,
// description) with `systemctl list-unit-files` (unit, state).
func parseServices(units, files string) []service {
	startup := map[string]string{}
	for line := range strings.Lines(files) {
		if f := strings.Fields(line); len(f) > 1 {
			startup[f[0]] = f[1]
		}
	}
	list := []service{}
	for line := range strings.Lines(units) {
		f := strings.Fields(line)
		if len(f) < 4 || f[1] != "loaded" {
			continue
		}
		list = append(list, service{f[0], strings.Join(f[4:], " "), f[2], f[3], startup[f[0]]})
	}
	return list
}

func listServices(w http.ResponseWriter, r *http.Request) {
	units, err := hostCommand(r.Context(), "systemctl", "list-units", "--type=service", "--all", "--plain", "--no-legend", "--no-pager", "--full").Output()
	if err != nil {
		fail(w, http.StatusNotImplemented, "Nie udało się odczytać usług. Ta zakładka wymaga systemd.")
		return
	}
	files, _ := hostCommand(r.Context(), "systemctl", "list-unit-files", "--type=service", "--no-legend", "--no-pager", "--full").Output()
	writeJSON(w, http.StatusOK, parseServices(string(units), string(files)))
}

func serviceAction(w http.ResponseWriter, r *http.Request) {
	unit, action := r.PathValue("unit"), r.PathValue("action")
	if !serviceUnit.MatchString(unit) || !slices.Contains([]string{"start", "stop", "restart", "enable", "disable"}, action) {
		fail(w, http.StatusBadRequest, "Nieprawidłowa usługa lub akcja.")
		return
	}
	if (unit == "docker.service" || unit == "containerd.service") && (action == "stop" || action == "disable") {
		fail(w, http.StatusConflict, "Panel działa w Dockerze, więc wyłączyłby sam siebie. Zrób to przez SSH.")
		return
	}
	if out, err := hostCommand(r.Context(), "systemctl", action, "--", unit).CombinedOutput(); err != nil {
		fail(w, http.StatusConflict, strings.TrimSpace(string(out)))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func streamServiceLogs(ctx context.Context, conn *websocket.Conn, r *http.Request) error {
	ctx = conn.CloseRead(ctx)
	unit := r.PathValue("unit")
	if !serviceUnit.MatchString(unit) {
		return errors.New("nieprawidłowa usługa")
	}
	cmd := hostCommand(ctx, "journalctl", "--unit="+unit, "--lines=500", "--follow", "--no-pager", "--output=short-iso")
	out := wsWriter{ctx, conn}
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Run(); ctx.Err() == nil {
		return err
	}
	return nil
}
