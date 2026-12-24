package main

import (
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"
	"time"
)

// gameCommand types one line into the game's own console, like `docker attach`
// would. Unlike RCON it needs no setup and works while the game is still starting.
func gameCommand(w http.ResponseWriter, r *http.Request) {
	var in struct{ Command string }
	if !readJSON(w, r, &in) {
		return
	}
	// Control characters would act as keys: Ctrl+C stops the server.
	in.Command = strings.TrimSpace(in.Command)
	if in.Command == "" || len(in.Command) > 1000 || strings.ContainsFunc(in.Command, func(r rune) bool { return r < ' ' || r == 0x7f }) {
		fail(w, http.StatusBadRequest, "Wpisz jedno polecenie w jednym wierszu.")
		return
	}
	id := r.PathValue("id")
	if !containerID.MatchString(id) {
		fail(w, http.StatusBadRequest, "Nieprawidłowy kontener.")
		return
	}
	d, err := findGameData(r.Context(), id)
	if err != nil {
		failDocker(w, err)
		return
	}
	if !d.running {
		fail(w, http.StatusConflict, "Serwer jest zatrzymany. Najpierw go uruchom.")
		return
	}
	if err := typeLine(r.Context(), d.id, in.Command); err != nil {
		failDocker(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func typeLine(ctx context.Context, id, line string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", "http://docker/containers/"+id+"/attach?stream=1&stdin=1", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "tcp")
	res, err := docker.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	stdin, ok := res.Body.(io.Writer)
	if res.StatusCode != http.StatusSwitchingProtocols || !ok {
		return errors.New("Docker nie otworzył konsoli gry")
	}
	_, err = io.WriteString(stdin, line+"\r") // what the Enter key sends
	return err
}

// saveBeforeStop tells Terraria to save and quit. Its image does not pass
// Docker's stop signal on, so a plain stop would kill it and lose progress.
// The stop must follow at once, or the restart policy brings the server back.
func (d gameData) saveBeforeStop(ctx context.Context) {
	if d.game != "terraria" || !d.running {
		return
	}
	if err := typeLine(ctx, d.id, "exit"); err != nil {
		log.Printf("terraria %s: nie udało się zapisać świata przed zatrzymaniem: %v", d.name, err)
	}
}
