package main

import (
	"archive/tar"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeDocker answers the Engine API calls with handlers and records every call.
func fakeDocker(t *testing.T, handlers map[string]http.HandlerFunc) *[]string {
	socket := filepath.Join(t.TempDir(), "d.sock")
	l, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	calls := &[]string{}
	mux := http.NewServeMux()
	for pattern, h := range handlers {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			*calls = append(*calls, r.Method+" "+r.URL.Path)
			h(w, r)
		})
	}
	srv := &httptest.Server{Listener: l, Config: &http.Server{Handler: mux}}
	srv.Start()
	t.Cleanup(srv.Close)
	t.Cleanup(docker.CloseIdleConnections)
	docker.CloseIdleConnections()
	t.Setenv("DOCKER_SOCKET", socket)
	hostRoot = t.TempDir()
	t.Cleanup(func() { hostRoot = "" })
	os.MkdirAll(hostRoot+"/var/log", 0o755)
	return calls
}

func reply(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		io.WriteString(w, body)
	}
}

// do sends one request and waits until the job it started is over.
func do(t *testing.T, h http.HandlerFunc, pattern, method, path, body string) (int, string, jobState) {
	mux := http.NewServeMux()
	mux.HandleFunc(pattern, h)
	w := call(mux, method, path, body)
	for range 200 {
		if !currentJob().Running {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	log, _ := os.ReadFile(hostRoot + jobLog)
	return w.Code, w.Body.String() + string(log), currentJob()
}

func TestCreateContainer(t *testing.T) {
	var got struct {
		Image      string
		Tty        bool
		Labels     map[string]string
		HostConfig struct {
			PortBindings map[string][]portBinding
			Memory       int64
			Binds        []string
		}
	}
	started := http.StatusNoContent
	calls := fakeDocker(t, map[string]http.HandlerFunc{
		"GET /containers/taken/json": reply(200, "{}"),
		"GET /containers/new/json":   reply(404, `{"message":"no such container"}`),
		"POST /images/create": func(w http.ResponseWriter, r *http.Request) {
			if q := r.URL.Query().Get("fromImage"); q != "itzg/minecraft-server:latest" {
				t.Error("pulled", q)
			}
			io.WriteString(w, `{"status":"Pulling","id":"abc"}{"status":"Downloading","id":"abc","progressDetail":{"total":9}}{"status":"Pull complete","id":"abc"}`)
		},
		"POST /containers/create": func(w http.ResponseWriter, r *http.Request) {
			json.NewDecoder(r.Body).Decode(&got)
			reply(201, `{"Id":"0123456789ab"}`)(w, r)
		},
		"POST /containers/0123456789ab/start": func(w http.ResponseWriter, r *http.Request) {
			reply(started, `{"message":"port is already allocated"}`)(w, r)
		},
		"DELETE /containers/0123456789ab": reply(204, ""),
	})
	body := `{"name":"new","image":"itzg/minecraft-server","game":"minecraft-java","env":["EULA=TRUE"],"ports":["25565:25565"],"volumes":["v:/data"],"memoryMB":64}`
	code, log, job := do(t, createContainer, "POST /c", "POST", "/c", body)
	if code != 202 || job.Error != "" || !strings.Contains(log, "Pull complete") || strings.Contains(log, "Downloading") {
		t.Error(code, job, log)
	}
	if got.Image != "itzg/minecraft-server:latest" || !got.Tty || got.Labels[gameLabel] != "minecraft-java" ||
		got.HostConfig.PortBindings["25565/tcp"][0].HostPort != "25565" || got.HostConfig.Memory != 64<<20 || got.HostConfig.Binds[0] != "v:/data" {
		t.Errorf("%+v", got)
	}

	started = 500
	if _, _, job := do(t, createContainer, "POST /c", "POST", "/c", body); !strings.Contains(job.Error, "allocated") || (*calls)[len(*calls)-1] != "DELETE /containers/0123456789ab" {
		t.Error("container that failed to start was left behind:", job, *calls)
	}
	if code, _, _ := do(t, createContainer, "POST /c", "POST", "/c", `{"name":"taken","image":"a"}`); code != 409 {
		t.Error("existing name accepted:", code)
	}
}

func TestBackupAndRestore(t *testing.T) {
	const id = "0123456789ab"
	label, source := "minecraft-java", "/vol/gra-mc/_data"
	var restored string
	calls := fakeDocker(t, map[string]http.HandlerFunc{
		"GET /containers/{ref}/json": func(w http.ResponseWriter, _ *http.Request) {
			json.NewEncoder(w).Encode(map[string]any{"Id": id, "Name": "/mc", "State": map[string]bool{"Running": true},
				"Config": map[string]any{"Labels": map[string]string{gameLabel: label}},
				"Mounts": []map[string]string{{"Type": "volume", "Source": source, "Destination": "/data"}}})
		},
		"POST /containers/" + id + "/stop":  reply(204, ""),
		"POST /containers/" + id + "/start": reply(204, ""),
		"GET /containers/" + id + "/archive": func(w http.ResponseWriter, _ *http.Request) {
			tw := tar.NewWriter(w)
			tw.WriteHeader(&tar.Header{Name: "data/world", Mode: 0o644, Size: 5})
			io.WriteString(tw, "hello")
			tw.Close()
		},
		"PUT /containers/" + id + "/archive": func(_ http.ResponseWriter, r *http.Request) {
			tr := tar.NewReader(r.Body)
			h, err := tr.Next()
			if err != nil {
				t.Error(err)
				return
			}
			b, _ := io.ReadAll(tr)
			restored = r.URL.Query().Get("path") + "|" + h.Name + "|" + string(b)
		},
	})
	data := hostRoot + source
	os.MkdirAll(data+"/old", 0o755)
	outside := hostRoot + "/vol/other"
	os.WriteFile(outside, nil, 0o600)
	os.Symlink(hostRoot+"/vol", data+"/link")

	if code, log, job := do(t, startBackup, "POST /b/{id}", "POST", "/b/"+id, ""); code != 202 || job.Error != "" {
		t.Fatal(code, job, log)
	}
	files, _ := os.ReadDir(hostRoot + backupDir)
	if len(files) != 1 || !backupFile.MatchString(files[0].Name()) {
		t.Fatal(files)
	}
	file := files[0].Name()
	if _, err := os.Stat(data + "/old"); err != nil {
		t.Error("backup changed the data")
	}

	restore := func(file string) (int, string, jobState) {
		return do(t, startRestore, "POST /r/{file}", "POST", "/r/"+file, "")
	}
	*calls = nil
	if code, log, job := restore(file); code != 202 || job.Error != "" || restored != "/|data/world|hello" {
		t.Error(code, job, log, restored)
	}
	if want := "GET /containers/mc/json,POST /containers/" + id + "/stop,PUT /containers/" + id + "/archive,POST /containers/" + id + "/start"; strings.Join(*calls, ",") != want {
		t.Error("order:", *calls)
	}
	if left, _ := os.ReadDir(data); len(left) != 0 {
		t.Error("old files left:", left)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Error("restore followed a symlink out of the volume")
	}

	// A damaged copy must not cost the current world.
	os.WriteFile(data+"/world", nil, 0o600)
	whole, _ := os.ReadFile(filepath.Join(hostRoot+backupDir, file))
	bad := "mc_20200101-000000.tar.gz"
	os.WriteFile(filepath.Join(hostRoot+backupDir, bad), whole[:len(whole)/2], 0o600)
	if _, _, job := restore(bad); job.Error == "" {
		t.Error("damaged copy accepted")
	}
	// Neither may anything outside a volume be emptied, nor a non-game container.
	for _, s := range []string{"", "/", "/vol"} {
		source = s
		if code, _, _ := restore(file); code == 202 {
			t.Errorf("source %q accepted", s)
		}
	}
	source, label = "/vol/gra-mc/_data", ""
	if code, _, _ := restore(file); code == 202 {
		t.Error("non-game container accepted")
	}
	if _, err := os.Stat(data + "/world"); err != nil {
		t.Error("world lost")
	}
}

func TestOneJobAtATime(t *testing.T) {
	fakeDocker(t, nil)
	release := make(chan struct{})
	startJob(httptest.NewRecorder(), "a", "", func(*os.File) error { <-release; return nil })
	w := httptest.NewRecorder()
	startJob(w, "b", "", func(*os.File) error { t.Error("second job ran"); return nil })
	if w.Code != 409 {
		t.Error(w.Code)
	}
	close(release)
	for currentJob().Running {
		time.Sleep(time.Millisecond)
	}
}

func TestPendingChanges(t *testing.T) {
	dir := t.TempDir()
	git := func(in string, args ...string) {
		cmd := exec.Command("git", append([]string{"-C", in, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
	}
	origin, clone := dir+"/origin", dir+"/clone"
	git(dir, "init", "-q", "-b", "main", origin)
	git(origin, "commit", "-q", "--allow-empty", "-m", "first")
	git(dir, "clone", "-q", origin, clone)
	fakeDocker(t, map[string]http.HandlerFunc{
		"GET /containers/json": reply(200, `[{"Labels":{"com.docker.compose.project.working_dir":"`+clone+`"}}]`),
	})
	if got, err := pendingChanges(t.Context(), "dev"); err != nil || len(got) != 0 {
		t.Error(got, err)
	}
	git(origin, "commit", "-q", "--allow-empty", "-m", "second")
	if got, err := pendingChanges(t.Context(), "dev"); err != nil || len(got) != 1 || got[0] != "second" {
		t.Error(got, err)
	}
}
