package main

import (
	"context"
	"io"
	"net/http"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/coder/websocket"
)

const (
	jobLog  = "/var/log/vps-panel-job.log"
	jobUnit = "vps-panel-job"
)

type jobState struct {
	Action  string `json:"action"`
	Subject string `json:"subject"`
	Running bool   `json:"running"`
	Error   string `json:"error"`
}

// shortcut: job state lives in memory, so after a panel restart a still-running
// job is not shown; persist it if that ever matters (apt's own lock keeps it safe).
var (
	jobMu sync.Mutex
	job   jobState
)

func currentJob() jobState {
	jobMu.Lock()
	defer jobMu.Unlock()
	return job
}

func jobStatus(w http.ResponseWriter, _ *http.Request) { writeJSON(w, http.StatusOK, currentJob()) }

// startJob runs one long task at a time and logs its output for streamJob. The
// task is not tied to the request: killing dpkg or a backup halfway does damage.
func startJob(w http.ResponseWriter, action, subject string, run func(log *os.File) error) {
	jobMu.Lock()
	defer jobMu.Unlock()
	if job.Running {
		fail(w, http.StatusConflict, "Inna operacja jeszcze trwa. Poczekaj, aż się skończy.")
		return
	}
	log, err := os.OpenFile(hostRoot+jobLog, os.O_CREATE|os.O_TRUNC|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		fail(w, http.StatusInternalServerError, "Panel musi działać jako root: "+err.Error())
		return
	}
	job = jobState{Action: action, Subject: subject, Running: true}
	go func() {
		err := run(log)
		if err != nil {
			io.WriteString(log, "\nBłąd: "+err.Error()+"\n")
		}
		log.Close()
		jobMu.Lock()
		defer jobMu.Unlock()
		job.Running = false
		if err != nil {
			job.Error = err.Error()
		}
	}()
	writeJSON(w, http.StatusAccepted, job)
}

// hostJob runs a program in its own systemd unit where possible, so that
// restarting this container (Docker upgrade, panel update) does not kill it.
func hostJob(args ...string) func(*os.File) error {
	return func(log *os.File) error {
		var cmd *exec.Cmd
		if _, err := os.Stat(hostRoot + "/run/systemd/system"); err != nil {
			cmd = hostCommand(context.Background(), "env", args...)
		} else {
			cmd = hostCommand(context.Background(), "systemd-run", append([]string{"--quiet", "--wait", "--collect",
				"--unit=" + jobUnit, "-p", "StandardOutput=append:" + jobLog, "-p", "StandardError=inherit", "env"}, args...)...)
		}
		cmd.Stdout, cmd.Stderr = log, log
		return cmd.Run()
	}
}

// streamJob replays the current job's log from the start and follows it to the end.
func streamJob(ctx context.Context, conn *websocket.Conn, _ *http.Request) error {
	ctx = conn.CloseRead(ctx)
	f, err := os.Open(hostRoot + jobLog)
	if err != nil {
		return err
	}
	defer f.Close()
	for {
		// Read the state first: output written before the job ended is then never missed.
		running := currentJob().Running
		if _, err := io.Copy(wsWriter{ctx, conn}, f); err != nil {
			return nil
		}
		if !running {
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(200 * time.Millisecond):
		}
	}
}
