package main

import (
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

const backupDir = "/var/backups/vps-panel"

// <container name>_<date>-<time>.tar.gz
var backupFile = regexp.MustCompile(`^([a-zA-Z0-9][a-zA-Z0-9_.-]{1,62})_\d{8}-\d{6}\.tar\.gz$`)

type gameData struct {
	id, name    string
	running     bool
	game        string
	env         map[string]string
	destination string // path inside the container
	source      string // the volume's directory on the host
}

// findGameData looks up a game server and its single data volume.
func findGameData(ctx context.Context, idOrName string) (gameData, error) {
	var info struct {
		ID, Name string
		State    struct{ Running bool }
		Config   struct {
			Labels map[string]string
			Env    []string
		}
		Mounts []struct{ Type, Source, Destination string }
	}
	if err := dockerGet(ctx, "/containers/"+idOrName+"/json", &info); err != nil {
		return gameData{}, err
	}
	d := gameData{id: info.ID, name: strings.TrimPrefix(info.Name, "/"), running: info.State.Running,
		game: info.Config.Labels[gameLabel], env: map[string]string{}}
	for _, e := range info.Config.Env {
		key, value, _ := strings.Cut(e, "=")
		d.env[key] = value
	}
	volumes := 0
	for _, m := range info.Mounts {
		if m.Type == "volume" && !anonymousVolume(m.Source) {
			d.destination, d.source = m.Destination, m.Source
			volumes++
		}
	}
	// Restoring empties this directory on the host, so accept nothing but a volume's own.
	if d.game == "" || volumes != 1 || !filepath.IsAbs(d.source) || path.Base(d.source) != "_data" {
		return d, errors.New("to działa tylko dla serwerów z zakładki Gry")
	}
	return d, nil
}

// anonymousVolume recognises volumes an image declares by itself; their names are 64 hex digits.
func anonymousVolume(source string) bool {
	name := path.Base(path.Dir(source))
	return len(name) == 64 && containerID.MatchString(name)
}

// whileStopped stops the server so its files are complete, and starts it again
// afterwards, also when fn fails.
func (d gameData) whileStopped(log io.Writer, fn func(context.Context) error) error {
	ctx := context.Background()
	if d.running {
		fmt.Fprintln(log, "Zatrzymuję serwer, żeby zapisał świat…")
		d.saveBeforeStop(ctx)
		if err := dockerPost(ctx, "/containers/"+d.id+"/stop"); err != nil {
			return err
		}
	}
	err := fn(ctx)
	if d.running {
		fmt.Fprintln(log, "Uruchamiam serwer…")
		err = errors.Join(err, dockerPost(ctx, "/containers/"+d.id+"/start"))
	}
	return err
}

func startBackup(w http.ResponseWriter, r *http.Request) {
	if !containerID.MatchString(r.PathValue("id")) {
		fail(w, http.StatusBadRequest, "Nieprawidłowy kontener.")
		return
	}
	d, err := findGameData(r.Context(), r.PathValue("id"))
	if err != nil {
		failDocker(w, err)
		return
	}
	startJob(w, "backup", d.name, func(log *os.File) error {
		return d.whileStopped(log, func(ctx context.Context) error { return d.backup(ctx, log) })
	})
}

func (d gameData) backup(ctx context.Context, log io.Writer) error {
	dir := hostRoot + backupDir
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	res, err := dockerDo(ctx, "GET", "/containers/"+d.id+"/archive?path="+url.QueryEscape(d.destination))
	if err != nil {
		return err
	}
	defer res.Body.Close()
	name := d.name + "_" + time.Now().Format("20060102-150405") + ".tar.gz"
	// Written under another name first, so a cut-off backup never looks complete.
	partial := filepath.Join(dir, name+".partial")
	defer os.Remove(partial)
	f, err := os.OpenFile(partial, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	fmt.Fprintln(log, "Zapisuję", backupDir+"/"+name)
	gz, _ := gzip.NewWriterLevel(f, gzip.BestSpeed)
	if _, err := io.Copy(gz, res.Body); err != nil {
		return err
	}
	if err := errors.Join(gz.Close(), f.Sync()); err != nil {
		return err
	}
	if err := os.Rename(partial, filepath.Join(dir, name)); err != nil {
		return err
	}
	fmt.Fprintln(log, "Kopia gotowa.")
	return nil
}

type backupInfo struct {
	File   string    `json:"file"`
	Server string    `json:"server"`
	Size   int64     `json:"size"`
	Time   time.Time `json:"time"`
}

func listBackups(w http.ResponseWriter, _ *http.Request) {
	entries, err := os.ReadDir(hostRoot + backupDir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	list := []backupInfo{}
	for _, e := range entries {
		m := backupFile.FindStringSubmatch(e.Name())
		info, err := e.Info()
		if m == nil || err != nil {
			continue
		}
		list = append(list, backupInfo{e.Name(), m[1], info.Size(), info.ModTime()})
	}
	slices.SortFunc(list, func(a, b backupInfo) int { return b.Time.Compare(a.Time) })
	writeJSON(w, http.StatusOK, list)
}

func removeBackup(w http.ResponseWriter, r *http.Request) {
	file := r.PathValue("file")
	if !backupFile.MatchString(file) {
		fail(w, http.StatusBadRequest, "Nieprawidłowa nazwa kopii.")
		return
	}
	if err := os.Remove(filepath.Join(hostRoot+backupDir, file)); err != nil {
		fail(w, http.StatusInternalServerError, "Nie udało się usunąć kopii: "+err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func startRestore(w http.ResponseWriter, r *http.Request) {
	file := r.PathValue("file")
	m := backupFile.FindStringSubmatch(file)
	if m == nil {
		fail(w, http.StatusBadRequest, "Nieprawidłowa nazwa kopii.")
		return
	}
	d, err := findGameData(r.Context(), m[1])
	var de dockerError
	if errors.As(err, &de) && de.status == http.StatusNotFound {
		fail(w, http.StatusNotFound, "Najpierw utwórz serwer o nazwie "+m[1]+", a potem przywróć kopię.")
		return
	}
	if err != nil {
		failDocker(w, err)
		return
	}
	startJob(w, "restore", d.name, func(log *os.File) error {
		archive := filepath.Join(hostRoot+backupDir, file)
		// The current world is deleted below, so first make sure the copy is readable.
		fmt.Fprintln(log, "Sprawdzam kopię…")
		if err := readGzip(archive, func(r io.Reader) error { _, err := io.Copy(io.Discard, r); return err }); err != nil {
			return fmt.Errorf("kopia jest uszkodzona, nic nie zmieniono: %w", err)
		}
		return d.whileStopped(log, func(ctx context.Context) error {
			fmt.Fprintln(log, "Przywracam pliki…")
			if err := emptyDir(hostRoot + d.source); err != nil {
				return err
			}
			return readGzip(archive, func(r io.Reader) error {
				res, err := dockerSend(ctx, "PUT", "/containers/"+d.id+"/archive?path="+url.QueryEscape(path.Dir(d.destination)), "application/x-tar", r)
				if err != nil {
					return err
				}
				fmt.Fprintln(log, "Kopia przywrócona.")
				return res.Body.Close()
			})
		})
	})
}

func readGzip(name string, fn func(io.Reader) error) error {
	f, err := os.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	return fn(gz)
}

func emptyDir(dir string) error {
	entries, err := os.ReadDir(dir)
	for _, e := range entries {
		err = errors.Join(err, os.RemoveAll(filepath.Join(dir, e.Name())))
	}
	return err
}
