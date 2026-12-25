package main

import (
	"archive/zip"
	"bufio"
	"cmp"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
)

const maxModSize = 1 << 30

// modSupport says where a game server keeps its mods and what it can load.
type modSupport struct {
	Folder     string   `json:"folder"`     // inside the data volume; empty when mods are impossible
	Extensions []string `json:"extensions"` // accepted uploads
	Loaders    []string `json:"loaders"`    // Modrinth loaders; empty means upload only
	Reason     string   `json:"reason"`     // why mods are impossible
	CanSwitch  bool     `json:"canSwitch"`  // switchToPaper would help
	unzip      bool
}

func supportFor(d gameData) modSupport {
	jar := []string{".jar"}
	switch d.game {
	case "minecraft-java":
		switch kind := strings.ToUpper(d.env["TYPE"]); kind {
		case "PAPER":
			return modSupport{Folder: "plugins", Extensions: jar, Loaders: []string{"paper", "spigot", "bukkit"}}
		case "FABRIC", "FORGE", "NEOFORGE":
			return modSupport{Folder: "mods", Extensions: jar, Loaders: []string{strings.ToLower(kind)}}
		}
		return modSupport{CanSwitch: d.plainMinecraft(), Reason: "Zwykły serwer Minecrafta nie obsługuje wtyczek. Paper to ten sam Minecraft z obsługą wtyczek; gracze nie muszą nic instalować."}
	case "factorio":
		return modSupport{Folder: "mods", Extensions: []string{".zip"}}
	case "valheim":
		if d.env["BEPINEX"] == "true" {
			return modSupport{Folder: "bepinex/plugins", Extensions: []string{".dll", ".zip"}, unzip: true}
		}
		return modSupport{Reason: "Ten serwer powstał bez obsługi modów. Zatrzymaj go i usuń (świat zostanie), a potem utwórz pod tą samą nazwą z włączoną opcją Mody."}
	}
	return modSupport{Reason: "Panel nie obsługuje modów do tej gry."}
}

// validModName accepts a plain file name with one of the allowed extensions.
func validModName(name string, extensions []string) bool {
	return len(name) <= 200 && name != "" && name[0] != '.' && !strings.ContainsAny(name, "/\\") &&
		!strings.ContainsFunc(name, func(r rune) bool { return r < ' ' || r == 0x7f }) &&
		(extensions == nil || slices.Contains(extensions, strings.ToLower(path.Ext(name))))
}

// openMods opens the server's data volume. os.Root keeps every access inside
// it, even if the game (or a mod) plants symlinks to host files.
func openMods(w http.ResponseWriter, r *http.Request) (*os.Root, gameData, modSupport, bool) {
	if !containerID.MatchString(r.PathValue("id")) {
		fail(w, http.StatusBadRequest, "Nieprawidłowy kontener.")
		return nil, gameData{}, modSupport{}, false
	}
	d, err := findGameData(r.Context(), r.PathValue("id"))
	if err != nil {
		failDocker(w, err)
		return nil, d, modSupport{}, false
	}
	root, err := os.OpenRoot(hostRoot + d.source)
	if err != nil {
		fail(w, http.StatusInternalServerError, "Nie udało się otworzyć danych serwera: "+err.Error())
		return nil, d, modSupport{}, false
	}
	return root, d, supportFor(d), true
}

// openSupported is openMods for changes: it refuses servers without mods.
func openSupported(w http.ResponseWriter, r *http.Request) (*os.Root, modSupport, bool) {
	root, _, support, ok := openMods(w, r)
	if ok && support.Folder == "" {
		root.Close()
		fail(w, http.StatusConflict, support.Reason)
		return nil, support, false
	}
	return root, support, ok
}

type modFile struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

func listMods(w http.ResponseWriter, r *http.Request) {
	root, d, support, ok := openMods(w, r)
	if !ok {
		return
	}
	defer root.Close()
	out := struct {
		modSupport
		Version string    `json:"version"`
		Files   []modFile `json:"files"`
	}{support, "", []modFile{}}
	if support.Folder != "" {
		entries, err := fs.ReadDir(root.FS(), support.Folder)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			fail(w, http.StatusInternalServerError, err.Error())
			return
		}
		for _, e := range entries {
			// Folders are settings that plugins create, except for unpacked Valheim mods.
			info, err := e.Info()
			if err != nil || !validModName(e.Name(), nil) || (e.IsDir() && !support.unzip) ||
				(!e.IsDir() && !validModName(e.Name(), support.Extensions)) {
				continue
			}
			file := modFile{Name: e.Name()}
			if !e.IsDir() {
				file.Size = info.Size()
			}
			out.Files = append(out.Files, file)
		}
	}
	if d.game == "minecraft-java" {
		out.Version = minecraftVersion(root)
	}
	writeJSON(w, http.StatusOK, out)
}

// Anchored to the start of the line, with nothing but the log's own prefix
// before it: players can write anything they like in the chat.
var startingVersion = regexp.MustCompile(`^(?:\[[^\]]*\] ?)*:? ?(?:\(Minecraft\) )?Starting minecraft server version ([\w.-]+)\s*$`)

// minecraftVersion reads the version from the last start's log: the VERSION
// setting is often just LATEST. The game begins a new log every midnight, so
// the line may be in an older, compressed one.
func minecraftVersion(root *os.Root) string {
	if v := versionInLog(root, "logs/latest.log"); v != "" {
		return v
	}
	entries, _ := fs.ReadDir(root.FS(), "logs")
	type oldLog struct {
		name string
		time time.Time
	}
	var logs []oldLog
	for _, e := range entries {
		if info, err := e.Info(); err == nil && rotatedLog.MatchString(e.Name()) {
			logs = append(logs, oldLog{e.Name(), info.ModTime()})
		}
	}
	slices.SortFunc(logs, func(a, b oldLog) int { return b.time.Compare(a.time) })
	// shortcut: a server running over a year without a restart is not recognised.
	for _, l := range logs[:min(len(logs), 400)] {
		if v := versionInLog(root, "logs/"+l.name); v != "" {
			return v
		}
	}
	return ""
}

var rotatedLog = regexp.MustCompile(`^\d{4}-\d\d-\d\d-\d+\.log\.gz$`)

func versionInLog(root *os.Root, name string) string {
	f, err := openRegular(root, name)
	if err != nil {
		return ""
	}
	defer f.Close()
	var content io.Reader = f
	if strings.HasSuffix(name, ".gz") {
		if content, err = gzip.NewReader(f); err != nil {
			return ""
		}
	}
	// Each start begins a new log, so the line is always near the top.
	scanner := bufio.NewScanner(io.LimitReader(content, 1<<20))
	for scanner.Scan() {
		if m := startingVersion.FindStringSubmatch(scanner.Text()); m != nil {
			return m[1]
		}
	}
	return ""
}

func uploadMod(w http.ResponseWriter, r *http.Request) {
	root, support, ok := openSupported(w, r)
	if !ok {
		return
	}
	defer root.Close()
	name := r.URL.Query().Get("name")
	if !validModName(name, support.Extensions) {
		fail(w, http.StatusBadRequest, "Ta gra przyjmuje pliki: "+strings.Join(support.Extensions, ", "))
		return
	}
	if err := saveMod(root, support, name, http.MaxBytesReader(w, r.Body, maxModSize)); err != nil {
		fail(w, http.StatusInternalServerError, "Nie udało się zapisać pliku: "+err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func removeMod(w http.ResponseWriter, r *http.Request) {
	root, support, ok := openSupported(w, r)
	if !ok {
		return
	}
	defer root.Close()
	name := r.PathValue("name")
	if !validModName(name, nil) {
		fail(w, http.StatusBadRequest, "Nieprawidłowa nazwa pliku.")
		return
	}
	if err := root.RemoveAll(path.Join(support.Folder, name)); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// saveMod writes a mod under a temporary name first, so the game never loads half a file.
func saveMod(root *os.Root, support modSupport, name string, content io.Reader) error {
	if err := makeDirs(root, support.Folder); err != nil {
		return err
	}
	temporary := path.Join(support.Folder, ".vps-panel-"+rand.Text())
	defer root.Remove(temporary)
	if _, err := writeOwned(root, temporary, content); err != nil {
		return err
	}
	if support.unzip && strings.EqualFold(path.Ext(name), ".zip") {
		return unzipMod(root, temporary, path.Join(support.Folder, strings.TrimSuffix(name, path.Ext(name))))
	}
	return root.Rename(temporary, path.Join(support.Folder, name))
}

func unzipMod(root *os.Root, archive, target string) (err error) {
	f, err := openRegular(root, archive)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	z, err := zip.NewReader(f, info.Size())
	if err != nil {
		return err
	}
	if err := root.RemoveAll(target); err != nil { // files of an older version
		return err
	}
	defer func() {
		if err != nil {
			root.RemoveAll(target) // never leave half a mod
		}
	}()
	left := int64(maxModSize)
	for _, entry := range z.File {
		name := strings.ReplaceAll(entry.Name, "\\", "/") // some Windows tools write these
		if !fs.ValidPath(strings.TrimSuffix(name, "/")) {
			return fmt.Errorf("archiwum zawiera niedozwoloną ścieżkę %q", entry.Name)
		}
		full := path.Join(target, name)
		if strings.HasSuffix(name, "/") {
			if err := makeDirs(root, full); err != nil {
				return err
			}
			continue
		}
		if err := makeDirs(root, path.Dir(full)); err != nil {
			return err
		}
		content, err := entry.Open()
		if err != nil {
			return err
		}
		// Count real bytes: the sizes an archive declares can lie.
		written, err := writeOwned(root, full, io.LimitReader(content, left+1))
		content.Close()
		if err != nil {
			return err
		}
		if left -= written; left < 0 {
			return errors.New("archiwum jest za duże")
		}
	}
	return nil
}

// own gives a new file to the volume's owner: games rarely run as root.
func own(root *os.Root, name string) error {
	info, err := root.Stat(".")
	if err != nil {
		return err
	}
	owner := info.Sys().(*syscall.Stat_t)
	return root.Lchown(name, int(owner.Uid), int(owner.Gid))
}

func makeDirs(root *os.Root, dir string) error {
	made := ""
	for part := range strings.SplitSeq(dir, "/") {
		made = path.Join(made, part)
		if err := root.Mkdir(made, 0o755); errors.Is(err, fs.ErrExist) {
			continue
		} else if err != nil {
			return err
		}
		if err := own(root, made); err != nil {
			return err
		}
	}
	return nil
}

// writeOwned always creates a new file. The game controls this directory, so an
// existing entry could be a device, a pipe or a link: it is removed, never opened.
func writeOwned(root *os.Root, name string, content io.Reader) (int64, error) {
	if err := root.RemoveAll(name); err != nil {
		return 0, err
	}
	f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(f, content)
	return n, errors.Join(err, f.Close(), own(root, name))
}

// openRegular opens a file for reading but refuses devices and pipes, which
// could reach the host's hardware or block forever.
func openRegular(root *os.Root, name string) (*os.File, error) {
	notRegular := errors.New(name + " nie jest zwykłym plikiem")
	if info, err := root.Lstat(name); err != nil {
		return nil, err
	} else if !info.Mode().IsRegular() {
		return nil, notRegular
	}
	// Checked again after opening, in case it was swapped in between.
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		f.Close()
		return nil, notRegular
	}
	return f, nil
}

// Modrinth: a public catalogue of Minecraft mods and plugins, no key needed.
var (
	modrinthAPI = "https://api.modrinth.com/v2"
	modrinthCDN = "https://cdn.modrinth.com/"
	modCategory = regexp.MustCompile(`^[a-z-]{1,30}$`)
	projectID   = regexp.MustCompile(`^[\w!@$()+.-]{2,64}$`)
	modrinth    = &http.Client{Timeout: 5 * time.Minute}
)

func modrinthGet(ctx context.Context, address string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "vps-panel")
	res, err := modrinth.Do(req)
	if err != nil {
		return nil, fmt.Errorf("brak połączenia z Modrinth: %w", err)
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("Modrinth odpowiedział błędem %d", res.StatusCode)
	}
	return res, nil
}

func modrinthJSON(ctx context.Context, path string, query url.Values, out any) error {
	res, err := modrinthGet(ctx, modrinthAPI+path+"?"+query.Encode())
	if err != nil {
		return err
	}
	defer res.Body.Close()
	return json.NewDecoder(io.LimitReader(res.Body, 32<<20)).Decode(out)
}

// openCatalogue prepares a server for Modrinth: known loader and game version.
func openCatalogue(w http.ResponseWriter, r *http.Request) (*os.Root, modSupport, string, bool) {
	root, support, ok := openSupported(w, r)
	if !ok {
		return nil, support, "", false
	}
	version := minecraftVersion(root)
	if len(support.Loaders) == 0 || version == "" {
		root.Close()
		fail(w, http.StatusConflict, "Nie znam jeszcze wersji gry. Uruchom serwer i poczekaj, aż wystartuje.")
		return nil, support, "", false
	}
	return root, support, version, true
}

func jsonList(items ...string) string {
	b, _ := json.Marshal(items)
	return string(b)
}

func searchMods(w http.ResponseWriter, r *http.Request) {
	root, support, version, ok := openCatalogue(w, r)
	if !ok {
		return
	}
	root.Close()
	loaders := make([]string, len(support.Loaders))
	for i, l := range support.Loaders {
		loaders[i] = "categories:" + l
	}
	category := r.URL.Query().Get("category")
	if category != "" && !modCategory.MatchString(category) {
		fail(w, http.StatusBadRequest, "Nieprawidłowa kategoria.")
		return
	}
	facets := "[" + jsonList(loaders...) + "," + jsonList("versions:"+version) + "," + jsonList("server_side:required", "server_side:optional")
	if category != "" {
		facets += "," + jsonList("categories:"+category)
	}
	facets += "]"
	query := url.Values{"query": {r.URL.Query().Get("q")}, "facets": {facets}, "limit": {"20"}}
	if query.Get("query") == "" {
		query.Set("index", "downloads") // just browsing: most popular first
	}
	var found struct {
		Hits []struct {
			ID          string `json:"project_id"`
			Slug        string `json:"slug"`
			Title       string `json:"title"`
			Description string `json:"description"`
			Downloads   int64  `json:"downloads"`
		} `json:"hits"`
	}
	if err := modrinthJSON(r.Context(), "/search", query, &found); err != nil {
		fail(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, found.Hits)
}

type modVersion struct {
	ProjectID    string `json:"project_id"`
	Type         string `json:"version_type"`
	Dependencies []struct {
		ProjectID string `json:"project_id"`
		Type      string `json:"dependency_type"`
	} `json:"dependencies"`
	Files []modDownload `json:"files"`
}

type modDownload struct {
	URL      string            `json:"url"`
	Filename string            `json:"filename"`
	Primary  bool              `json:"primary"`
	Hashes   map[string]string `json:"hashes"`
}

func installMod(w http.ResponseWriter, r *http.Request) {
	var in struct{ Project string }
	if !readJSON(w, r, &in) {
		return
	}
	if !projectID.MatchString(in.Project) {
		fail(w, http.StatusBadRequest, "Nieprawidłowy dodatek.")
		return
	}
	root, support, version, ok := openCatalogue(w, r)
	if !ok {
		return
	}
	defer root.Close()
	installed, err := installProject(r.Context(), root, support, version, in.Project, map[string]bool{})
	if err != nil {
		fail(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, installed)
}

// installProject installs the newest matching version, required dependencies first.
func installProject(ctx context.Context, root *os.Root, support modSupport, version, project string, seen map[string]bool) ([]string, error) {
	if seen[project] {
		return nil, nil
	}
	seen[project] = true
	if len(seen) > 30 {
		return nil, errors.New("dodatek ma za dużo zależności")
	}
	var versions []modVersion
	query := url.Values{"loaders": {jsonList(support.Loaders...)}, "game_versions": {jsonList(version)}}
	if err := modrinthJSON(ctx, "/project/"+url.PathEscape(project)+"/version", query, &versions); err != nil {
		return nil, err
	}
	if len(versions) == 0 {
		return nil, fmt.Errorf("dodatek %s nie ma wersji dla Minecrafta %s", project, version)
	}
	// Newest first; prefer stable releases over betas.
	best := versions[max(slices.IndexFunc(versions, func(v modVersion) bool { return v.Type == "release" }), 0)]
	seen[best.ProjectID] = true // the same project may be named by slug and by id

	installed := []string{}
	for _, dep := range best.Dependencies {
		if dep.Type != "required" || !projectID.MatchString(dep.ProjectID) {
			continue
		}
		more, err := installProject(ctx, root, support, version, dep.ProjectID, seen)
		if err != nil {
			return nil, err
		}
		installed = append(installed, more...)
	}
	if len(best.Files) == 0 {
		return nil, errors.New("dodatek nie ma pliku do pobrania")
	}
	file := best.Files[max(slices.IndexFunc(best.Files, func(f modDownload) bool { return f.Primary }), 0)]
	if !strings.HasPrefix(file.URL, modrinthCDN) || !validModName(file.Filename, support.Extensions) {
		return nil, errors.New("Modrinth podał nieoczekiwany plik, przerwano")
	}
	res, err := modrinthGet(ctx, file.URL)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if err := saveMod(root, support, file.Filename, &checkedReader{r: io.LimitReader(res.Body, maxModSize), want: file.Hashes["sha512"]}); err != nil {
		return nil, fmt.Errorf("%s: %w", file.Filename, err)
	}
	return append(installed, file.Filename), nil
}

// checkedReader fails at the end of the stream when the checksum is wrong, so
// saveMod never puts a damaged download in place.
type checkedReader struct {
	r    io.Reader
	want string
	sum  hash.Hash
}

func (c *checkedReader) Read(p []byte) (int, error) {
	if c.sum == nil {
		c.sum = sha512.New()
	}
	n, err := c.r.Read(p)
	c.sum.Write(p[:n])
	if err == io.EOF && !strings.EqualFold(hex.EncodeToString(c.sum.Sum(nil)), cmp.Or(c.want, "-")) {
		return n, errors.New("suma kontrolna się nie zgadza, plik odrzucono")
	}
	return n, err
}
