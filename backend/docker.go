package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

var containerID = regexp.MustCompile(`^[a-f0-9]{12,64}$`)

var docker = &http.Client{Transport: &http.Transport{
	DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", env("DOCKER_SOCKET", "/var/run/docker.sock"))
	},
}}

type dockerError struct {
	status  int
	message string
}

func (e dockerError) Error() string { return e.message }

// dockerDo calls the Docker Engine API; the caller closes the response body.
func dockerDo(ctx context.Context, method, path string) (*http.Response, error) {
	return dockerSend(ctx, method, path, "", nil)
}

func dockerSend(ctx context.Context, method, path, contentType string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, "http://docker"+path, body)
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	res, err := docker.Do(req)
	if err != nil {
		return nil, dockerError{http.StatusBadGateway, "Brak połączenia z Dockerem: " + err.Error()}
	}
	if res.StatusCode >= 400 {
		defer res.Body.Close()
		var body struct{ Message string }
		json.NewDecoder(res.Body).Decode(&body)
		return nil, dockerError{res.StatusCode, body.Message}
	}
	return res, nil
}

func dockerGet(ctx context.Context, path string, out any) error {
	res, err := dockerDo(ctx, "GET", path)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	return json.NewDecoder(res.Body).Decode(out)
}

func failDocker(w http.ResponseWriter, err error) {
	var de dockerError
	// Docker's own 401 must not look like an expired panel session.
	if errors.As(err, &de) && de.status != http.StatusUnauthorized {
		fail(w, de.status, de.message)
		return
	}
	fail(w, http.StatusBadGateway, err.Error())
}

type container struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Image  string `json:"image"`
	State  string `json:"state"`
	Status string `json:"status"`
	Ports  []port `json:"ports"`
	Self   bool   `json:"self"`
	Game   string `json:"game"`
}

type port struct {
	Private int    `json:"private"`
	Public  int    `json:"public"`
	Type    string `json:"type"`
}

func fetchContainers(ctx context.Context, query string) ([]container, error) {
	var raw []struct {
		ID, Image, State, Status string
		Names                    []string
		Labels                   map[string]string
		Ports                    []struct {
			PrivatePort, PublicPort int
			Type                    string
		}
	}
	if err := dockerGet(ctx, "/containers/json"+query, &raw); err != nil {
		return nil, err
	}
	list := []container{}
	for _, c := range raw {
		out := container{ID: c.ID, Image: c.Image, State: c.State, Status: c.Status, Ports: []port{}, Self: c.Labels["vps-panel"] != "", Game: c.Labels[gameLabel]}
		if len(c.Names) > 0 {
			out.Name = strings.TrimPrefix(c.Names[0], "/")
		}
		seen := map[port]bool{} // Docker lists IPv4 and IPv6 bindings separately.
		for _, p := range c.Ports {
			if q := (port{p.PrivatePort, p.PublicPort, p.Type}); !seen[q] {
				seen[q] = true
				out.Ports = append(out.Ports, q)
			}
		}
		list = append(list, out)
	}
	return list, nil
}

func listContainers(w http.ResponseWriter, r *http.Request) {
	list, err := fetchContainers(r.Context(), "?all=1")
	if err != nil {
		failDocker(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

type cpuStats struct {
	CPUUsage struct {
		TotalUsage float64 `json:"total_usage"`
	} `json:"cpu_usage"`
	SystemUsage float64 `json:"system_cpu_usage"`
	OnlineCPUs  float64 `json:"online_cpus"`
}

type rawStats struct {
	CPU    cpuStats `json:"cpu_stats"`
	PreCPU cpuStats `json:"precpu_stats"`
	Memory struct {
		Usage uint64            `json:"usage"`
		Limit uint64            `json:"limit"`
		Stats map[string]uint64 `json:"stats"`
	} `json:"memory_stats"`
}

type usage struct {
	CPU      float64 `json:"cpu"`
	MemUsed  uint64  `json:"memUsed"`
	MemLimit uint64  `json:"memLimit"`
}

// summary follows `docker stats`: 100% is one full core, page cache excluded.
func (s rawStats) summary() usage {
	u := usage{MemUsed: s.Memory.Usage, MemLimit: s.Memory.Limit}
	cache, ok := s.Memory.Stats["total_inactive_file"] // cgroup v1
	if !ok {
		cache = s.Memory.Stats["inactive_file"] // cgroup v2
	}
	if cache < u.MemUsed {
		u.MemUsed -= cache
	}
	used := s.CPU.CPUUsage.TotalUsage - s.PreCPU.CPUUsage.TotalUsage
	system := s.CPU.SystemUsage - s.PreCPU.SystemUsage
	if used > 0 && system > 0 {
		u.CPU = used / system * s.CPU.OnlineCPUs * 100
	}
	return u
}

func containerStats(w http.ResponseWriter, r *http.Request) {
	list, err := fetchContainers(r.Context(), "")
	if err != nil {
		failDocker(w, err)
		return
	}
	// Docker needs ~1 s per container to measure CPU, so ask in parallel.
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	out := map[string]usage{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, c := range list {
		wg.Go(func() {
			var s rawStats
			if dockerGet(ctx, "/containers/"+c.ID+"/stats?stream=false", &s) != nil {
				return // it stopped in the meantime
			}
			mu.Lock()
			defer mu.Unlock()
			out[c.ID] = s.summary()
		})
	}
	wg.Wait()
	writeJSON(w, http.StatusOK, out)
}

func containerAction(w http.ResponseWriter, r *http.Request) {
	id, action := r.PathValue("id"), r.PathValue("action")
	if !containerID.MatchString(id) || (action != "start" && action != "stop" && action != "restart") {
		fail(w, http.StatusBadRequest, "Nieprawidłowy kontener lub akcja.")
		return
	}
	if action != "start" {
		if d, err := findGameData(r.Context(), id); err == nil {
			d.saveBeforeStop(r.Context())
		}
	}
	dockerCommand(w, r, "POST", "/containers/"+id+"/"+action)
}

// removeContainer refuses running containers (Docker returns 409) and keeps volumes.
func removeContainer(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !containerID.MatchString(id) {
		fail(w, http.StatusBadRequest, "Nieprawidłowy kontener.")
		return
	}
	dockerCommand(w, r, "DELETE", "/containers/"+id)
}

func dockerCommand(w http.ResponseWriter, r *http.Request, method, path string) {
	res, err := dockerDo(r.Context(), method, path)
	if err != nil {
		failDocker(w, err)
		return
	}
	res.Body.Close()
	w.WriteHeader(http.StatusNoContent)
}

func streamContainerLogs(ctx context.Context, conn *websocket.Conn, r *http.Request) error {
	ctx = conn.CloseRead(ctx)
	id := r.PathValue("id")
	if !containerID.MatchString(id) {
		return errors.New("nieprawidłowy kontener")
	}
	var info struct{ Config struct{ Tty bool } }
	if err := dockerGet(ctx, "/containers/"+id+"/json", &info); err != nil {
		return err
	}
	res, err := dockerDo(ctx, "GET", "/containers/"+id+"/logs?follow=1&stdout=1&stderr=1&tail=500")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if info.Config.Tty {
		_, err = io.Copy(wsWriter{ctx, conn}, res.Body)
	} else {
		err = demux(wsWriter{ctx, conn}, res.Body)
	}
	if ctx.Err() != nil {
		return nil
	}
	return err
}

// demux strips Docker's 8-byte frame headers (stream type, big-endian length).
func demux(w io.Writer, r io.Reader) error {
	var header [8]byte
	for {
		if _, err := io.ReadFull(r, header[:]); err == io.EOF {
			return nil
		} else if err != nil {
			return err
		}
		if _, err := io.CopyN(w, r, int64(binary.BigEndian.Uint32(header[4:]))); err != nil {
			return err
		}
	}
}
