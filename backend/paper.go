package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"
)

var paperAPI = "https://fill.papermc.io/v3/projects/paper"

// switchToPaper turns a plain Minecraft server into Paper, which loads plugins.
// It keeps the exact game version: opening a world in an older one damages it.
func switchToPaper(w http.ResponseWriter, r *http.Request) {
	root, d, _, ok := openMods(w, r)
	if !ok {
		return
	}
	version := minecraftVersion(root)
	root.Close()
	if !d.plainMinecraft() {
		fail(w, http.StatusConflict, "Na Paper można zmienić tylko zwykły serwer Minecraft Java.")
		return
	}
	if version == "" {
		fail(w, http.StatusConflict, "Nie znam jeszcze wersji gry. Uruchom serwer i poczekaj, aż wystartuje.")
		return
	}
	channel, err := paperChannel(r.Context(), version)
	if err != nil {
		fail(w, http.StatusBadGateway, err.Error())
		return
	}
	startJob(w, "paper", d.name, func(log *os.File) error {
		fmt.Fprintf(log, "Zmieniam serwer na Paper %s.\n", version)
		if channel != "STABLE" {
			fmt.Fprintln(log, "Uwaga: Paper dla tej wersji gry jest jeszcze w fazie testów ("+channel+").")
		}
		return d.recreate(log, map[string]string{"TYPE": "PAPER", "VERSION": version})
	})
}

func (d gameData) plainMinecraft() bool {
	kind := strings.ToUpper(d.env["TYPE"])
	return d.game == "minecraft-java" && (kind == "" || kind == "VANILLA")
}

// paperChannel says how mature Paper's newest build for a game version is.
func paperChannel(ctx context.Context, version string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", paperAPI+"/versions/"+url.PathEscape(version)+"/builds/latest", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "vps-panel")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("brak połączenia z PaperMC: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return "", fmt.Errorf("Paper nie obsługuje jeszcze Minecrafta %s. Spróbuj za jakiś czas", version)
	}
	var build struct{ Channel string }
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("PaperMC odpowiedział błędem %d", res.StatusCode)
	}
	return build.Channel, json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&build)
}

// recreate replaces the container with one that differs only in env, after a
// backup. The old container is kept until the new one runs, so a failure undoes it.
func (d gameData) recreate(log io.Writer, env map[string]string) (err error) {
	ctx := context.Background()
	var old struct {
		Config     map[string]any
		HostConfig map[string]any
	}
	if err := dockerGet(ctx, "/containers/"+d.id+"/json", &old); err != nil {
		return err
	}
	vars := slices.DeleteFunc(slices.Sorted(envLines(d.env)), func(line string) bool {
		key, _, _ := strings.Cut(line, "=")
		_, replaced := env[key]
		return replaced
	})
	config := old.Config
	config["Env"] = slices.AppendSeq(vars, envLines(env))
	delete(config, "Hostname")                    // the old container's id
	old.HostConfig["CapDrop"] = []string{"MKNOD"} // as in runContainer
	config["HostConfig"] = old.HostConfig
	body, err := json.Marshal(config)
	if err != nil {
		return err
	}

	fmt.Fprintln(log, "Zatrzymuję serwer, żeby zapisał świat…")
	if err := dockerPost(ctx, "/containers/"+d.id+"/stop"); err != nil {
		return err
	}
	aside, created := "", ""
	defer func() {
		if err == nil {
			return
		}
		fmt.Fprintln(log, "Nie udało się, przywracam poprzedni serwer…")
		if created != "" {
			err = errors.Join(err, dockerDelete(ctx, created))
		}
		if aside != "" {
			err = errors.Join(err, dockerPost(ctx, "/containers/"+d.id+"/rename?name="+url.QueryEscape(d.name)))
		}
		if d.running {
			err = errors.Join(err, dockerPost(ctx, "/containers/"+d.id+"/start"))
		}
	}()
	if err := d.backup(ctx, log); err != nil {
		return err
	}
	oldName := d.name + "-poprzedni"
	if err := dockerPost(ctx, "/containers/"+d.id+"/rename?name="+url.QueryEscape(oldName)); err != nil {
		return err
	}
	aside = oldName
	res, err := dockerSend(ctx, "POST", "/containers/create?name="+url.QueryEscape(d.name), "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	var made struct{ ID string }
	err = json.NewDecoder(res.Body).Decode(&made)
	res.Body.Close()
	if err != nil {
		return err
	}
	created = made.ID
	if err := dockerPost(ctx, "/containers/"+created+"/start"); err != nil {
		return err
	}
	// The new server runs, so a leftover old container is no reason to undo it.
	if err := dockerDelete(ctx, d.id); err != nil {
		fmt.Fprintln(log, "Nie udało się usunąć starego kontenera", oldName+":", err)
	}
	fmt.Fprintln(log, "Gotowe. Serwer pobiera Paper i startuje; postęp widać w Konsoli.")
	return nil
}

func envLines(env map[string]string) func(func(string) bool) {
	return func(yield func(string) bool) {
		for key, value := range env {
			if !yield(key + "=" + value) {
				return
			}
		}
	}
}

func dockerDelete(ctx context.Context, id string) error {
	res, err := dockerDo(ctx, "DELETE", "/containers/"+id)
	if err == nil {
		res.Body.Close()
	}
	return err
}
