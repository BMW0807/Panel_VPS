package main

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	"github.com/shirou/gopsutil/v4/net"
)

const sampleEvery = 2 * time.Second

type mount struct {
	Path  string `json:"path"`
	Used  uint64 `json:"used"`
	Total uint64 `json:"total"`
}

type sample struct {
	Time      int64     `json:"time"`
	Host      string    `json:"host"`
	OS        string    `json:"os"`
	Uptime    uint64    `json:"uptime"`
	Load      []float64 `json:"load"`
	CPU       float64   `json:"cpu"`
	Cores     []float64 `json:"cores"`
	MemUsed   uint64    `json:"memUsed"`
	MemTotal  uint64    `json:"memTotal"`
	SwapUsed  uint64    `json:"swapUsed"`
	SwapTotal uint64    `json:"swapTotal"`
	Mounts    []mount   `json:"mounts"`
	DiskRead  float64   `json:"diskRead"`
	DiskWrite float64   `json:"diskWrite"`
	NetDown   float64   `json:"netDown"`
	NetUp     float64   `json:"netUp"`
}

// counters are cumulative; rates come from the difference of two readings.
type counters struct {
	at                      time.Time
	cores                   []cpu.TimesStat
	read, written, down, up uint64
}

func readCounters() (counters, error) {
	c := counters{at: time.Now()}
	var err error
	if c.cores, err = cpu.Times(true); err != nil {
		return c, err
	}
	disks, err := disk.IOCounters()
	if err != nil {
		return c, err
	}
	for name, d := range disks {
		if countsAsDisk(name) {
			c.read += d.ReadBytes
			c.written += d.WriteBytes
		}
	}
	nics, err := net.IOCounters(true)
	if err != nil {
		return c, err
	}
	for _, n := range nics {
		if !virtualNIC(n.Name) {
			c.down += n.BytesRecv
			c.up += n.BytesSent
		}
	}
	return c, nil
}

// countsAsDisk skips partitions and stacked devices, whose I/O is already
// counted on the physical disk below them.
func countsAsDisk(name string) bool {
	if _, err := os.Stat("/sys/block/" + name); err != nil {
		return false
	}
	return !hasAnyPrefix(name, "loop", "ram", "zram", "dm-", "md")
}

// virtualNIC skips interfaces whose traffic also passes through a real one.
func virtualNIC(name string) bool {
	return hasAnyPrefix(name, "lo", "veth", "docker", "br-", "virbr", "tun", "tap", "wg", "tailscale")
}

func hasAnyPrefix(s string, prefixes ...string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// rate is per second; a counter reset (reboot, hot-unplug) reads as zero.
func rate(now, before uint64, seconds float64) float64 {
	if now < before || seconds <= 0 {
		return 0
	}
	return float64(now-before) / seconds
}

func busyPercent(now, before cpu.TimesStat) float64 {
	busy := func(t cpu.TimesStat) float64 {
		return t.User + t.Nice + t.System + t.Irq + t.Softirq + t.Steal
	}
	used := busy(now) - busy(before)
	total := used + now.Idle + now.Iowait - before.Idle - before.Iowait
	if total <= 0 {
		return 0
	}
	return min(max(100*used/total, 0), 100)
}

func readMounts() []mount {
	parts, _ := disk.Partitions(false)
	seen := map[string]bool{}
	mounts := []mount{}
	for _, p := range parts {
		// One device can be mounted many times (btrfs subvolumes, bind mounts).
		if seen[p.Device] || strings.HasPrefix(p.Device, "/dev/loop") {
			continue
		}
		u, err := disk.Usage(hostRoot() + p.Mountpoint)
		if err != nil || u.Total == 0 {
			continue
		}
		seen[p.Device] = true
		mounts = append(mounts, mount{p.Mountpoint, u.Used, u.Used + u.Free})
	}
	return mounts
}

func takeSample(now, before counters) (sample, error) {
	seconds := now.at.Sub(before.at).Seconds()
	s := sample{
		Time:      now.at.UnixMilli(),
		Mounts:    readMounts(),
		DiskRead:  rate(now.read, before.read, seconds),
		DiskWrite: rate(now.written, before.written, seconds),
		NetDown:   rate(now.down, before.down, seconds),
		NetUp:     rate(now.up, before.up, seconds),
	}
	for i := range min(len(now.cores), len(before.cores)) {
		p := busyPercent(now.cores[i], before.cores[i])
		s.Cores = append(s.Cores, p)
		s.CPU += p
	}
	s.CPU /= float64(max(len(s.Cores), 1))
	m, err := mem.VirtualMemory()
	if err != nil {
		return s, err
	}
	s.MemUsed, s.MemTotal = m.Total-m.Available, m.Total
	if sw, err := mem.SwapMemory(); err == nil {
		s.SwapUsed, s.SwapTotal = sw.Used, sw.Total
	}
	if l, err := load.Avg(); err == nil {
		s.Load = []float64{l.Load1, l.Load5, l.Load15}
	}
	s.Uptime, _ = host.Uptime()
	s.Host, s.OS = hostIdentity()
	return s, nil
}

func hostIdentity() (name, system string) {
	b, _ := os.ReadFile(hostRoot() + "/etc/hostname")
	name = strings.TrimSpace(string(b))
	b, _ = os.ReadFile(hostRoot() + "/etc/os-release")
	for line := range strings.Lines(string(b)) {
		if v, ok := strings.CutPrefix(line, "PRETTY_NAME="); ok {
			system = strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return name, system
}

func streamMetrics(ctx context.Context, conn *websocket.Conn, _ *http.Request) error {
	ctx = conn.CloseRead(ctx)
	before, err := readCounters()
	if err != nil {
		return err
	}
	tick := time.NewTicker(sampleEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
		now, err := readCounters()
		if err != nil {
			return err
		}
		s, err := takeSample(now, before)
		if err != nil {
			return err
		}
		before = now
		data, _ := json.Marshal(s)
		if send(ctx, conn, data) != nil {
			return nil
		}
	}
}
