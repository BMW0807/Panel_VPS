package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDownloadApp(t *testing.T) {
	github := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("the panel's token was sent to GitHub")
		}
		if r.URL.Path != "/panel-vps-1.0.0.apk" {
			w.WriteHeader(404)
			return
		}
		io.WriteString(w, "apk")
	}))
	defer github.Close()
	old := appReleases
	appReleases = github.URL + "/"
	defer func() { appReleases = old }()
	h, _ := testServer(t)
	if w := call(h, "GET", "/api/app/panel-vps-1.0.0.apk", ""); w.Code != 401 {
		t.Error("available without login", w.Code)
	}
	_, token, _ := signIn(h, "")
	for path, want := range map[string]int{"panel-vps-1.0.0.apk": 200, "latest.json": 502, "..%2f..%2fx": 400, "other.exe": 400} {
		w := call(h, "GET", "/api/app/"+path, "", "Authorization", "Bearer "+token)
		if w.Code != want || (want == 200 && w.Body.String() != "apk") {
			t.Error(path, w.Code, w.Body)
		}
	}
}
