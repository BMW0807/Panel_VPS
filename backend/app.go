package main

import (
	"io"
	"net/http"
	"regexp"
)

// appReleases holds the desktop and Android apps, published by release.sh. The
// apps check signatures themselves, so this panel only passes the files on.
var appReleases = "https://github.com/BMW0807/Panel_VPS/releases/latest/download/"

var appFile = regexp.MustCompile(`^(latest\.json|panel-vps[A-Za-z0-9._-]{1,80})$`)

func downloadApp(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	if !appFile.MatchString(name) {
		fail(w, http.StatusBadRequest, "Nieprawidłowa nazwa pliku.")
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), "GET", appReleases+name, nil)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	req.Header.Set("User-Agent", "vps-panel")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		fail(w, http.StatusBadGateway, "Serwer nie może pobrać aplikacji z GitHuba: "+err.Error())
		return
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		fail(w, http.StatusBadGateway, "Na GitHubie nie ma teraz tego pliku. Spróbuj później.")
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	if length := res.Header.Get("Content-Length"); length != "" {
		w.Header().Set("Content-Length", length) // lets the app notice a cut-off download
	}
	io.Copy(w, res.Body)
}
