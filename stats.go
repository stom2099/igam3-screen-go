package main

// System values read straight from /proc and /sys: no extra processes, few allocations.

import (
	"bytes"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type Stats struct {
	CPUPct, CPUTemp, CPUGHz float64
	CPUName                 string
	MemUsed, MemTotal       uint64
	DiskUsed, DiskTotal     uint64
	Iface, IP               string
	RxRate, TxRate          float64 // bytes/s
	Uptime                  time.Duration
	Load1, Load5, Load15    float64
}

type Collector struct {
	disk      string
	ifaceOpt  string
	tempPath  string
	freqPaths []string
	buf       []byte

	cpuIdle, cpuTotal uint64
	rx, tx            uint64
	netAt             time.Time
	ipAt              time.Time
	S                 Stats
}

func NewCollector(disk, iface string) *Collector {
	c := &Collector{disk: disk, ifaceOpt: iface, buf: make([]byte, 8192)}
	c.tempPath = findTempSensor()
	c.freqPaths, _ = filepath.Glob("/sys/devices/system/cpu/cpu[0-9]*/cpufreq/scaling_cur_freq")
	c.S.CPUName = cpuName()
	return c
}

// read returns up to len(c.buf) bytes of a file, reusing the buffer.
func (c *Collector) read(p string) []byte {
	f, err := os.Open(p)
	if err != nil {
		return nil
	}
	n, _ := f.Read(c.buf)
	f.Close()
	return c.buf[:n]
}

func (c *Collector) Update() {
	now := time.Now()
	s := &c.S

	// CPU load since last call
	if b := c.read("/proc/stat"); len(b) > 0 {
		line, _, _ := bytes.Cut(b, []byte{'\n'})
		f := bytes.Fields(line)
		var total, idle uint64
		for i := 1; i < len(f) && i <= 8; i++ {
			v, _ := strconv.ParseUint(string(f[i]), 10, 64)
			total += v
			if i == 4 || i == 5 { // idle, iowait
				idle += v
			}
		}
		if dt := total - c.cpuTotal; c.cpuTotal > 0 && dt > 0 {
			s.CPUPct = 100 * float64(dt-(idle-c.cpuIdle)) / float64(dt)
		}
		c.cpuIdle, c.cpuTotal = idle, total
	}
	if c.tempPath != "" {
		s.CPUTemp = float64(c.readInt(c.tempPath)) / 1000
	}
	if len(c.freqPaths) > 0 {
		var sum int64
		for _, p := range c.freqPaths {
			sum += c.readInt(p)
		}
		s.CPUGHz = float64(sum) / float64(len(c.freqPaths)) / 1e6
	}

	// Memory
	if b := c.read("/proc/meminfo"); len(b) > 0 {
		var total, avail uint64
		for len(b) > 0 {
			var line []byte
			line, b, _ = bytes.Cut(b, []byte{'\n'})
			if v, ok := bytes.CutPrefix(line, []byte("MemTotal:")); ok {
				total = kb(v)
			} else if v, ok := bytes.CutPrefix(line, []byte("MemAvailable:")); ok {
				avail = kb(v)
				break
			}
		}
		s.MemTotal, s.MemUsed = total, total-avail
	}

	// Disk
	var fs syscall.Statfs_t
	if syscall.Statfs(c.disk, &fs) == nil {
		bs := uint64(fs.Bsize)
		s.DiskTotal = fs.Blocks * bs
		s.DiskUsed = (fs.Blocks - fs.Bfree) * bs
	}

	// Interface and IP: they rarely change, look again every 30 s
	if now.Sub(c.ipAt) > 30*time.Second || s.IP == "" && now.Sub(c.ipAt) > 3*time.Second {
		c.ipAt = now
		iface := c.ifaceOpt
		if iface == "" || iface == "auto" {
			iface = c.defaultIface()
		}
		if iface != s.Iface {
			s.Iface, c.rx, c.tx = iface, 0, 0
		}
		s.IP = ipv4(iface)
	}

	// Network speed
	if b := c.read("/proc/net/dev"); len(b) > 0 && s.Iface != "" {
		for len(b) > 0 {
			var line []byte
			line, b, _ = bytes.Cut(b, []byte{'\n'})
			name, rest, ok := bytes.Cut(line, []byte{':'})
			if !ok || string(bytes.TrimSpace(name)) != s.Iface {
				continue
			}
			f := bytes.Fields(rest)
			if len(f) < 9 {
				break
			}
			rx, _ := strconv.ParseUint(string(f[0]), 10, 64)
			tx, _ := strconv.ParseUint(string(f[8]), 10, 64)
			if dt := now.Sub(c.netAt).Seconds(); c.rx > 0 && dt > 0 && rx >= c.rx && tx >= c.tx {
				s.RxRate, s.TxRate = float64(rx-c.rx)/dt, float64(tx-c.tx)/dt
			}
			c.rx, c.tx, c.netAt = rx, tx, now
			break
		}
	}

	// Uptime and load
	if f := bytes.Fields(c.read("/proc/uptime")); len(f) > 0 {
		v, _ := strconv.ParseFloat(string(f[0]), 64)
		s.Uptime = time.Duration(v) * time.Second
	}
	if f := bytes.Fields(c.read("/proc/loadavg")); len(f) >= 3 {
		s.Load1, _ = strconv.ParseFloat(string(f[0]), 64)
		s.Load5, _ = strconv.ParseFloat(string(f[1]), 64)
		s.Load15, _ = strconv.ParseFloat(string(f[2]), 64)
	}
}

func (c *Collector) readInt(p string) int64 {
	v, _ := strconv.ParseInt(string(bytes.TrimSpace(c.read(p))), 10, 64)
	return v
}

func kb(v []byte) uint64 {
	f := bytes.Fields(v)
	if len(f) == 0 {
		return 0
	}
	n, _ := strconv.ParseUint(string(f[0]), 10, 64)
	return n * 1024
}

// defaultIface is the interface of the default route.
func (c *Collector) defaultIface() string {
	b := c.read("/proc/net/route")
	for len(b) > 0 {
		var line []byte
		line, b, _ = bytes.Cut(b, []byte{'\n'})
		if f := bytes.Fields(line); len(f) > 2 && string(f[1]) == "00000000" {
			return string(f[0])
		}
	}
	return ""
}

func ipv4(iface string) string {
	ifi, err := net.InterfaceByName(iface)
	if err != nil {
		return ""
	}
	addrs, _ := ifi.Addrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil {
			return n.IP.String()
		}
	}
	return ""
}

// findTempSensor picks the CPU package temperature from hwmon, else a thermal zone.
func findTempSensor() string {
	prefer := []string{"coretemp", "k10temp", "zenpower", "cpu_thermal", "acpitz"}
	found := map[string]string{}
	dirs, _ := filepath.Glob("/sys/class/hwmon/hwmon*")
	for _, d := range dirs {
		name := readTrim(filepath.Join(d, "name"))
		if _, err := os.Stat(filepath.Join(d, "temp1_input")); err == nil && found[name] == "" {
			found[name] = filepath.Join(d, "temp1_input")
		}
	}
	for _, n := range prefer {
		if p := found[n]; p != "" {
			return p
		}
	}
	zones, _ := filepath.Glob("/sys/class/thermal/thermal_zone*")
	for _, z := range zones {
		if t := readTrim(filepath.Join(z, "type")); t == "x86_pkg_temp" || strings.Contains(t, "cpu") {
			return filepath.Join(z, "temp")
		}
	}
	return ""
}

// cpuName shortens "Intel(R) N100" / "AMD Ryzen 7 5800U with Radeon Graphics" for the card.
func cpuName() string {
	b, _ := os.ReadFile("/proc/cpuinfo")
	for _, line := range strings.Split(string(b), "\n") {
		if k, v, ok := strings.Cut(line, ":"); ok && strings.TrimSpace(k) == "model name" {
			v, _, _ = strings.Cut(v, "@")
			v, _, _ = strings.Cut(v, " with ")
			r := strings.NewReplacer("(R)", "", "(TM)", "", "(tm)", "", " CPU", "", " Processor", "",
				"Core ", "", "-Core", "", "Gen ", "")
			return strings.Join(strings.Fields(r.Replace(v)), " ")
		}
	}
	return ""
}
