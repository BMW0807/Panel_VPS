package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestSwitchToPaper(t *testing.T) {
	paper := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/versions/1.21.4/builds/latest" {
			w.WriteHeader(404)
			return
		}
		io.WriteString(w, `{"channel":"BETA"}`)
	}))
	defer paper.Close()
	old := paperAPI
	paperAPI = paper.URL
	defer func() { paperAPI = old }()

	const newID = "ba9876543210"
	for _, tc := range []struct {
		name, kind, version string
		startStatus, code   int
		failed              bool
		last                string // the call that ends the job
	}{
		{"works", "VANILLA", "1.21.4", 204, 202, false, "DELETE " + testID},
		{"undone when it does not start", "VANILLA", "1.21.4", 500, 202, true, "start " + testID},
		{"version unknown to Paper", "VANILLA", "99.1", 204, 502, false, ""},
		{"already modded", "FABRIC", "1.21.4", 204, 409, false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls []string
			var created struct {
				Image, Hostname string
				Env             []string
				HostConfig      struct {
					Memory  int64
					Binds   []string
					CapDrop []string
				}
			}
			note := func(name string, status int) http.HandlerFunc {
				return func(w http.ResponseWriter, r *http.Request) {
					calls = append(calls, strings.TrimSpace(name+" "+r.PathValue("id")+" "+r.URL.Query().Get("name")))
					w.WriteHeader(status)
					if status >= 400 {
						io.WriteString(w, `{"message":"port is taken"}`)
					}
				}
			}
			fakeDocker(t, map[string]http.HandlerFunc{
				"GET /containers/{id}/json": reply(200, `{"Id":"`+testID+`","Name":"/mc","State":{"Running":true},
					"Config":{"Image":"itzg/minecraft-server:latest","Hostname":"0123","Env":["EULA=TRUE","TYPE=`+tc.kind+`","VERSION=LATEST","MOTD=a=b"],"Labels":{"vps-panel.game":"minecraft-java"},"Tty":true},
					"HostConfig":{"Memory":8589934592,"Binds":["gra-minecraft-java-mc:/data"]},
					"Mounts":[{"Type":"volume","Source":"/vol/g/_data","Destination":"/data"}]}`),
				"GET /containers/{id}/archive": reply(200, "tar"),
				"POST /containers/{id}/stop":   note("stop", 204),
				"POST /containers/{id}/rename": note("rename", 204),
				"DELETE /containers/{id}":      note("DELETE", 204),
				"POST /containers/{id}/start": func(w http.ResponseWriter, r *http.Request) {
					status := 204
					if r.PathValue("id") == newID {
						status = tc.startStatus
					}
					note("start", status)(w, r)
				},
				"POST /containers/create": func(w http.ResponseWriter, r *http.Request) {
					calls = append(calls, "create "+r.URL.Query().Get("name"))
					json.NewDecoder(r.Body).Decode(&created)
					io.WriteString(w, `{"Id":"`+newID+`"}`)
				},
			})
			os.MkdirAll(hostRoot+"/vol/g/_data/logs", 0o755)
			os.WriteFile(hostRoot+"/vol/g/_data/logs/latest.log", []byte("Starting minecraft server version "+tc.version+"\n"), 0o644)

			code, out, state := do(t, switchToPaper, "POST /{id}/paper", "POST", "/"+testID+"/paper", "")
			if code != tc.code {
				t.Fatal(code, out)
			}
			if tc.code != 202 {
				if len(calls) != 0 {
					t.Error("touched the server:", calls)
				}
				return
			}
			if (state.Error != "") != tc.failed {
				t.Error(state, out)
			}
			want := []string{"stop " + testID, "rename " + testID + " mc-poprzedni", "create mc", "start " + newID}
			if tc.failed {
				want = append(want, "DELETE "+newID, "rename "+testID+" mc")
			}
			if want = append(want, tc.last); !slices.Equal(calls, want) {
				t.Errorf("%q", calls)
			}
			slices.Sort(created.Env)
			if !slices.Equal(created.Env, []string{"EULA=TRUE", "MOTD=a=b", "TYPE=PAPER", "VERSION=1.21.4"}) ||
				created.Hostname != "" || created.HostConfig.Memory != 8<<30 || len(created.HostConfig.Binds) != 1 || created.HostConfig.CapDrop[0] != "MKNOD" {
				t.Errorf("%+v", created)
			}
			if kept, _ := os.ReadDir(hostRoot + backupDir); len(kept) != 1 {
				t.Error("no backup made first")
			}
		})
	}
}
