package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// gameLabel marks containers made in the games view; its value is the game's id.
const gameLabel = "vps-panel.game"

var (
	containerName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{1,62}$`)
	imageName     = regexp.MustCompile(`^[a-z0-9]+([._:/@-]+[a-zA-Z0-9]+)*$`)
	portMapping   = regexp.MustCompile(`^(?:([\d.]+):)?(\d+)(?:-(\d+))?:(\d+)(?:-(\d+))?(?:/(tcp|udp))?$`)
	envVariable   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*=`)
)

type containerSpec struct {
	Name        string
	Image       string
	Env         []string // KEY=value
	Ports       []string // [ip:]host:container[/udp], ranges allowed
	Volumes     []string // volume-or-path:path[:ro]
	Command     []string
	MemoryMB    int64
	StopTimeout int
	Game        string
}

type portBinding struct {
	HostIp   string
	HostPort string
}

func parsePorts(mappings []string) (map[string][]portBinding, error) {
	out := map[string][]portBinding{}
	for _, mapping := range mappings {
		bad := fmt.Errorf("nieprawidłowy port %q, przykład: 8080:80 albo 127.0.0.1:8080:80/tcp", mapping)
		m := portMapping.FindStringSubmatch(mapping)
		if m == nil || (m[1] != "" && net.ParseIP(m[1]) == nil) {
			return nil, bad
		}
		number := func(s, fallback string) int {
			n, _ := strconv.Atoi(cmp.Or(s, fallback))
			return n
		}
		host, hostEnd := number(m[2], ""), number(m[3], m[2])
		inside, insideEnd := number(m[4], ""), number(m[5], m[4])
		if host < 1 || inside < 1 || hostEnd > 65535 || insideEnd > 65535 || hostEnd < host || hostEnd-host != insideEnd-inside {
			return nil, bad
		}
		for i := range hostEnd - host + 1 {
			key := fmt.Sprintf("%d/%s", inside+i, cmp.Or(m[6], "tcp"))
			out[key] = append(out[key], portBinding{m[1], strconv.Itoa(host + i)})
		}
	}
	return out, nil
}

func createContainer(w http.ResponseWriter, r *http.Request) {
	var spec containerSpec
	if !readJSON(w, r, &spec) {
		return
	}
	if !containerName.MatchString(spec.Name) {
		fail(w, http.StatusBadRequest, "Nazwa może mieć 2-63 znaki: litery, cyfry oraz _ . -")
		return
	}
	if !imageName.MatchString(spec.Image) {
		fail(w, http.StatusBadRequest, "Nieprawidłowa nazwa obrazu, przykład: nginx:alpine")
		return
	}
	for _, e := range spec.Env {
		if !envVariable.MatchString(e) {
			fail(w, http.StatusBadRequest, "Zmienne wpisz w postaci NAZWA=wartość.")
			return
		}
	}
	ports, err := parsePorts(spec.Ports)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	// Check before pulling, which can take many minutes.
	var de dockerError
	err = dockerGet(r.Context(), "/containers/"+spec.Name+"/json", &struct{}{})
	if err == nil {
		fail(w, http.StatusConflict, "Kontener o tej nazwie już istnieje.")
		return
	}
	if !errors.As(err, &de) || de.status != http.StatusNotFound {
		failDocker(w, err)
		return
	}
	startJob(w, "create", spec.Name, func(log *os.File) error { return runContainer(log, spec, ports) })
}

func runContainer(log io.Writer, spec containerSpec, ports map[string][]portBinding) error {
	ctx := context.Background()
	if !strings.Contains(spec.Image[strings.LastIndex(spec.Image, "/")+1:], ":") {
		spec.Image += ":latest" // without a tag the API pulls every tag there is
	}
	if err := pullImage(ctx, log, spec.Image); err != nil {
		if dockerGet(ctx, "/images/"+spec.Image+"/json", &struct{}{}) != nil {
			return err
		}
		fmt.Fprintln(log, "Nie udało się pobrać obrazu, używam kopii z serwera:", err)
	}
	exposed := map[string]struct{}{}
	for p := range ports {
		exposed[p] = struct{}{}
	}
	labels := map[string]string{}
	if spec.Game != "" {
		labels[gameLabel] = spec.Game
	}
	config := map[string]any{
		"Image": spec.Image, "Env": spec.Env, "ExposedPorts": exposed, "Labels": labels,
		"Tty": spec.Game != "", "OpenStdin": spec.Game != "", // game servers read commands from a terminal
		"HostConfig": map[string]any{
			"Binds": spec.Volumes, "PortBindings": ports, "Memory": spec.MemoryMB << 20,
			"RestartPolicy": map[string]string{"Name": "unless-stopped"},
		},
	}
	if spec.Game != "" {
		// The panel handles files from the game's volume: no device nodes there.
		config["HostConfig"].(map[string]any)["CapDrop"] = []string{"MKNOD"}
	}
	if len(spec.Command) > 0 {
		config["Cmd"] = spec.Command
	}
	if spec.StopTimeout > 0 {
		config["StopTimeout"] = spec.StopTimeout
	}
	body, err := json.Marshal(config)
	if err != nil {
		return err
	}
	res, err := dockerSend(ctx, "POST", "/containers/create?name="+spec.Name, "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var created struct{ ID string }
	if err := json.NewDecoder(res.Body).Decode(&created); err != nil {
		return err
	}
	if err := dockerPost(ctx, "/containers/"+created.ID+"/start"); err != nil {
		// Most often a taken port. Remove the leftover so the name can be used again.
		if res, err := dockerDo(ctx, "DELETE", "/containers/"+created.ID); err == nil {
			res.Body.Close()
		}
		return err
	}
	fmt.Fprintln(log, "Kontener", spec.Name, "działa.")
	return nil
}

func dockerPost(ctx context.Context, path string) error {
	res, err := dockerDo(ctx, "POST", path)
	if err == nil {
		res.Body.Close()
	}
	return err
}

func pullImage(ctx context.Context, log io.Writer, image string) error {
	res, err := dockerDo(ctx, "POST", "/images/create?fromImage="+url.QueryEscape(image))
	if err != nil {
		return err
	}
	defer res.Body.Close()
	for dec := json.NewDecoder(res.Body); ; {
		var line struct {
			Status, ID, Error string
			ProgressDetail    struct{ Total int64 }
		}
		if err := dec.Decode(&line); err == io.EOF {
			return nil
		} else if err != nil {
			return err
		}
		if line.Error != "" {
			return errors.New(line.Error)
		}
		if line.ProgressDetail.Total == 0 { // skip the many progress-bar updates
			fmt.Fprintln(log, strings.TrimSpace(line.ID+" "+line.Status))
		}
	}
}
