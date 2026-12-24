package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

const testID = "0123456789ab"

// gameServer fakes one game container and returns its data directory.
func gameServer(t *testing.T, game string, env []string, extra map[string]http.HandlerFunc) (http.Handler, string) {
	handlers := map[string]http.HandlerFunc{
		"GET /containers/{id}/json": func(w http.ResponseWriter, _ *http.Request) {
			json.NewEncoder(w).Encode(map[string]any{"Id": testID, "Name": "/g", "State": map[string]bool{"Running": true},
				"Config": map[string]any{"Labels": map[string]string{gameLabel: game}, "Env": env},
				"Mounts": []map[string]string{{"Type": "volume", "Source": "/vol/g/_data", "Destination": "/data"}}})
		},
	}
	for k, v := range extra {
		handlers[k] = v
	}
	fakeDocker(t, handlers)
	data := hostRoot + "/vol/g/_data"
	os.MkdirAll(data+"/logs", 0o755)
	os.WriteFile(data+"/logs/latest.log", []byte("[12:00:00 INFO]: Starting minecraft server version 1.21.4\n"), 0o644)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /{id}/command", gameCommand)
	mux.HandleFunc("POST /{id}/{action}", containerAction)
	mux.HandleFunc("GET /{id}/mods", listMods)
	mux.HandleFunc("POST /{id}/mods", installMod)
	mux.HandleFunc("PUT /{id}/mods/file", uploadMod)
	mux.HandleFunc("DELETE /{id}/mods/file/{name}", removeMod)
	return mux, data
}

func TestGameCommand(t *testing.T) {
	typed := make(chan string, 1)
	h, _ := gameServer(t, "minecraft-java", nil, map[string]http.HandlerFunc{
		"POST /containers/{id}/attach": func(w http.ResponseWriter, r *http.Request) {
			conn, buf, _ := http.NewResponseController(w).Hijack()
			defer conn.Close()
			io.WriteString(conn, "HTTP/1.1 101 UPGRADED\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\n")
			b, _ := io.ReadAll(buf)
			typed <- string(b)
		},
	})
	if w := call(h, "POST", "/"+testID+"/command", `{"command":" say zażółć "}`); w.Code != 204 {
		t.Fatal(w.Code, w.Body)
	}
	if got := <-typed; got != "say zażółć\r" {
		t.Errorf("%q", got)
	}
	for _, bad := range []string{"", "a\\nb", "\\u0003", "a\\u001bb"} {
		if w := call(h, "POST", "/"+testID+"/command", `{"command":"`+bad+`"}`); w.Code != 400 {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestInstallFromModrinth(t *testing.T) {
	h, data := gameServer(t, "minecraft-java", []string{"TYPE=FABRIC"}, nil)
	sum := sha512.Sum512([]byte("jar"))
	good := hex.EncodeToString(sum[:])
	hash := good
	var shop *httptest.Server
	shop = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		file := func(name, h string) string {
			return `"files":[{"url":"` + shop.URL + `/cdn/x","filename":"` + name + `","primary":true,"hashes":{"sha512":"` + h + `"}}]`
		}
		switch r.URL.Path {
		case "/project/big-mod/version":
			if q := r.URL.Query(); q.Get("loaders") != `["fabric"]` || q.Get("game_versions") != `["1.21.4"]` {
				t.Error(q)
			}
			// The dependency points back: this must not loop.
			io.WriteString(w, `[{"project_id":"BIG","version_type":"beta",`+file("beta.jar", good)+`},{"project_id":"BIG","version_type":"release","dependencies":[{"project_id":"API","dependency_type":"required"},{"project_id":"OPT","dependency_type":"optional"}],`+file("big+1.jar", hash)+`}]`)
		case "/project/API/version":
			io.WriteString(w, `[{"project_id":"API","version_type":"release","dependencies":[{"project_id":"BIG","dependency_type":"required"}],`+file("api.jar", good)+`}]`)
		case "/project/evil/version":
			io.WriteString(w, `[{"project_id":"evil",`+file("../evil.jar", good)+`}]`)
		case "/project/old/version":
			io.WriteString(w, `[]`)
		case "/cdn/x":
			io.WriteString(w, "jar")
		default:
			t.Error("unexpected", r.URL)
		}
	}))
	defer shop.Close()
	oldAPI, oldCDN := modrinthAPI, modrinthCDN
	modrinthAPI, modrinthCDN = shop.URL, shop.URL+"/cdn/"
	defer func() { modrinthAPI, modrinthCDN = oldAPI, oldCDN }()

	install := func(project string) *httptest.ResponseRecorder {
		return call(h, "POST", "/"+testID+"/mods", `{"project":"`+project+`"}`)
	}
	if w := install("big-mod"); w.Code != 200 || strings.TrimSpace(w.Body.String()) != `["api.jar","big+1.jar"]` {
		t.Error(w.Code, w.Body)
	}
	if b, _ := os.ReadFile(data + "/mods/big+1.jar"); string(b) != "jar" {
		t.Errorf("%q", b)
	}
	hash = strings.Repeat("0", 128)
	os.WriteFile(data+"/mods/big+1.jar", []byte("working"), 0o644)
	if w := install("big-mod"); w.Code != 502 {
		t.Error("wrong checksum accepted")
	}
	if b, _ := os.ReadFile(data + "/mods/big+1.jar"); string(b) != "working" {
		t.Error("a damaged download replaced a working mod")
	}
	for _, p := range []string{"evil", "old"} {
		if w := install(p); w.Code != 502 {
			t.Error(p, w.Code)
		}
	}
	if w := install("../x"); w.Code != 400 {
		t.Error(w.Code)
	}
	if w := call(h, "GET", "/"+testID+"/mods", ""); !strings.Contains(w.Body.String(), `"version":"1.21.4"`) || strings.Contains(w.Body.String(), "upload\"") {
		t.Error(w.Body)
	}
	if w := call(h, "DELETE", "/"+testID+"/mods/file/big+1.jar", ""); w.Code != 204 {
		t.Error(w.Code)
	}
	if _, err := os.Stat(data + "/mods/big+1.jar"); err == nil {
		t.Error("mod not removed")
	}
}

func TestModsStayInsideVolume(t *testing.T) {
	h, data := gameServer(t, "valheim", []string{"BEPINEX=true"}, nil)
	outside := hostRoot + "/etc"
	os.MkdirAll(outside, 0o755)
	os.WriteFile(outside+"/keep.dll", []byte("host"), 0o644)
	put := func(name, body string) int {
		return call(h, "PUT", "/"+testID+"/mods/file?name="+name, body).Code
	}
	archive := func(entries ...string) string {
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		for _, e := range entries {
			f, _ := z.Create(e)
			io.WriteString(f, "dll")
		}
		z.Close()
		return b.String()
	}
	if code := put("Mod.zip", archive("manifest.json", `plugins\Mod.dll`)); code != 204 {
		t.Error(code)
	}
	if _, err := os.Stat(data + "/bepinex/plugins/Mod/plugins/Mod.dll"); err != nil {
		t.Error(err)
	}
	if w := call(h, "GET", "/"+testID+"/mods", ""); !strings.Contains(w.Body.String(), `"name":"Mod"`) {
		t.Error("unpacked mod not listed:", w.Body)
	}
	if code := put("Bad.zip", archive("../../../../../etc/keep.dll")); code != 500 {
		t.Error("zip slip accepted", code)
	}
	if code := put("Half.zip", archive("ok.dll", "../x")); code != 500 {
		t.Error(code)
	}
	if _, err := os.Stat(data + "/bepinex/plugins/Half"); err == nil {
		t.Error("half-unpacked mod left behind")
	}
	for _, name := range []string{"x.sh", "..%2Fx.dll", ".x.dll", "x%00.dll", ""} {
		if code := put(name, "x"); code != 400 {
			t.Errorf("accepted %q: %d", name, code)
		}
	}
	// A game (or mod) that swaps its folder for a symlink must not reach the host.
	os.RemoveAll(data + "/bepinex/plugins")
	os.Symlink(outside, data+"/bepinex/plugins")
	if code := put("keep.dll", "evil"); code != 500 {
		t.Error("wrote through a symlink", code)
	}
	call(h, "DELETE", "/"+testID+"/mods/file/keep.dll", "")
	if b, _ := os.ReadFile(outside + "/keep.dll"); string(b) != "host" {
		t.Error("host file changed")
	}
}

func TestVanillaHasNoMods(t *testing.T) {
	h, _ := gameServer(t, "minecraft-java", []string{"TYPE=VANILLA"}, nil)
	if w := call(h, "PUT", "/"+testID+"/mods/file?name=a.jar", "x"); w.Code != 409 {
		t.Error(w.Code)
	}
}

func TestHostileVolumeFiles(t *testing.T) {
	h, data := gameServer(t, "minecraft-java", []string{"TYPE=PAPER"}, nil)
	os.Remove(data + "/logs/latest.log")
	os.MkdirAll(data+"/plugins", 0o755)
	for _, pipe := range []string{"/logs/latest.log", "/plugins/a.jar"} {
		if err := syscall.Mkfifo(data+pipe, 0o666); err != nil {
			t.Fatal(err)
		}
	}
	done := make(chan struct{})
	go func() { // a pipe with no other end blocks whoever opens it
		defer close(done)
		if w := call(h, "GET", "/"+testID+"/mods", ""); w.Code != 200 {
			t.Error(w.Code)
		}
		if w := call(h, "PUT", "/"+testID+"/mods/file?name=a.jar", "jar"); w.Code != 204 {
			t.Error(w.Code, w.Body)
		}
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("blocked on a pipe")
	}
	if b, _ := os.ReadFile(data + "/plugins/a.jar"); string(b) != "jar" {
		t.Errorf("%q", b)
	}
	root, _ := os.OpenRoot(data)
	defer root.Close()
	os.WriteFile(data+"/target", []byte("old"), 0o644)
	os.Symlink("target", data+"/link")
	if _, err := writeOwned(root, "link", strings.NewReader("new")); err != nil {
		t.Error(err)
	}
	if b, _ := os.ReadFile(data + "/target"); string(b) != "old" {
		t.Error("wrote through a link")
	}
}

func TestTerrariaSavesBeforeStop(t *testing.T) {
	for game, want := range map[string]string{"terraria": "exit\r,stop,exit\r,restart", "factorio": "stop,restart"} {
		t.Run(game, func(t *testing.T) {
			events := make(chan string, 8)
			docker := func(name string) http.HandlerFunc {
				return func(w http.ResponseWriter, _ *http.Request) { events <- name; w.WriteHeader(204) }
			}
			h, _ := gameServer(t, game, nil, map[string]http.HandlerFunc{
				"POST /containers/{id}/stop":    docker("stop"),
				"POST /containers/{id}/restart": docker("restart"),
				"POST /containers/{id}/attach": func(w http.ResponseWriter, r *http.Request) {
					conn, buf, _ := http.NewResponseController(w).Hijack()
					defer conn.Close()
					io.WriteString(conn, "HTTP/1.1 101 UPGRADED\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\n")
					line, _ := buf.ReadString('\r')
					events <- line
				},
			})
			got := []string{}
			for _, action := range []string{"stop", "restart"} {
				if w := call(h, "POST", "/"+testID+"/"+action, ""); w.Code != 204 {
					t.Fatal(w.Code, w.Body)
				}
				for range strings.Count(want, ",")/2 + 1 {
					got = append(got, <-events)
				}
			}
			slices.Sort(got) // the fake may record the line just after the stop
			expected := strings.Split(want, ",")
			slices.Sort(expected)
			if !slices.Equal(got, expected) {
				t.Errorf("%q", got)
			}
		})
	}
}
