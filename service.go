package main

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"
)

const (
	configPath = "/etc/byteterrain/config.toml"
	stateDir   = "/var/lib/byteterrain"
	binary     = "/usr/local/bin/byteterrain"
	unitPath   = "/etc/systemd/system/byteterrain.service"
	unit       = `[Unit]
Description=ByteTerrain storage explorer
After=network.target local-fs.target
StartLimitIntervalSec=0

[Service]
User=byteterrain
Group=byteterrain
ExecStart=/usr/local/bin/byteterrain daemon
Restart=on-failure
RestartSec=10
StateDirectory=byteterrain
StateDirectoryMode=0700
UMask=0077
NoNewPrivileges=yes
CapabilityBoundingSet=

[Install]
WantedBy=multi-user.target
`
)

func command(name string, args ...string) error {
	c := exec.Command(name, args...)
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	return c.Run()
}
func control(action string) error { return command("systemctl", action, "byteterrain.service") }
func install(c Config, resetSchedule bool) error {
	if os.Geteuid() != 0 {
		return errors.New("run service install with sudo")
	}
	if exec.Command("id", "-u", "byteterrain").Run() != nil {
		if e := command("useradd", "--system", "--user-group", "--home-dir", stateDir, "--no-create-home", "--shell", "/usr/sbin/nologin", "byteterrain"); e != nil {
			return e
		}
	}
	if c.HTTPSPort > 0 {
		for _, file := range []string{c.TLSCert, c.TLSKey} {
			if exec.Command("runuser", "-u", "byteterrain", "--", "test", "-r", file).Run() != nil {
				return fmt.Errorf("byteterrain cannot read %q", file)
			}
		}
	}
	if !c.FullScan {
		for _, t := range c.Targets {
			for _, flag := range []string{"-r", "-x"} {
				if exec.Command("runuser", "-u", "byteterrain", "--", "test", flag, t.Path).Run() != nil {
					return fmt.Errorf("grant byteterrain read and directory traversal access to %q before installing", t.Path)
				}
			}
		}
	}
	for _, dir := range []string{filepath.Dir(configPath), filepath.Dir(binary)} {
		if e := os.MkdirAll(dir, 0755); e != nil {
			return e
		}
	}
	data, e := toml.Marshal(c)
	if e != nil {
		return e
	}
	exe, e := os.ReadFile("/proc/self/exe")
	if e != nil {
		return e
	}
	if e = atomicWrite(binary, exe, 0755); e != nil {
		return e
	}
	if e = atomicWrite(configPath, data, 0644); e != nil {
		return e
	}
	if e = configureScanner(c.FullScan); e != nil {
		return e
	}
	webUnit := unit
	if c.FullScan {
		webUnit = strings.Replace(unit, "[Unit]", "[Unit]\nRequires=byteterrain-scan.socket\nAfter=byteterrain-scan.socket", 1)
	}
	if e = atomicWrite(unitPath, []byte(webUnit), 0644); e != nil {
		return e
	}
	if e = command("systemctl", "daemon-reload"); e != nil {
		return e
	}
	if e = control("enable"); e != nil {
		return e
	}
	if resetSchedule {
		if e := control("stop"); e != nil {
			return e
		}
		if e := os.Remove(filepath.Join(stateDir, "interval")); e != nil && !os.IsNotExist(e) {
			return e
		}
	}
	if e = control("restart"); e != nil {
		return e
	}
	host := c.Host
	if host == "0.0.0.0" || host == "" {
		host = "127.0.0.1"
	} else if host == "::" {
		host = "::1"
	}
	client := http.Client{Timeout: time.Second, Transport: &http.Transport{}}
	url := func(h string) string { return "http://" + net.JoinHostPort(h, fmt.Sprint(c.Port)) }
	for range 30 {
		resp, err := client.Get(url(host) + "/")
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == 200 && exec.Command("systemctl", "is-active", "--quiet", "byteterrain").Run() == nil {
				fmt.Println("ByteTerrain is running without authentication on", url(host))
				if c.HTTPSPort > 0 {
					fmt.Println("HTTPS enabled on port", c.HTTPSPort)
				}
				if c.Host == "0.0.0.0" || c.Host == "" {
					ips, _ := net.InterfaceAddrs()
					for _, addr := range ips {
						ip, _, _ := net.ParseCIDR(addr.String())
						if ip.To4() != nil && !ip.IsLoopback() {
							fmt.Println(url(ip.String()))
						}
					}
				}
				return nil
			}
		}
		time.Sleep(300 * time.Millisecond)
	}
	return errors.New("service unavailable, check byteterrain service logs")
}
func service(args []string) error {
	switch args[0] {
	case "status", "start", "restart", "stop":
		return control(args[0])
	case "logs":
		return command("journalctl", "-u", "byteterrain", "-n", "100", "--no-pager")
	case "uninstall":
		if os.Geteuid() != 0 {
			return errors.New("run service uninstall with sudo")
		}
		purge := len(args) == 2 && args[1] == "--purge"
		if len(args) > 1 && !purge {
			return errors.New("expected uninstall [--purge]")
		}
		if purge {
			fmt.Print("Delete all ByteTerrain settings and reports? Type DELETE: ")
			var s string
			fmt.Scanln(&s)
			if strings.TrimSpace(s) != "DELETE" {
				return errors.New("canceled")
			}
		}
		if e := command("systemctl", "disable", "--now", "byteterrain.service"); e != nil {
			return e
		}
		if e := removeScanner(); e != nil {
			return e
		}
		for _, p := range []string{unitPath, binary} {
			if e := os.Remove(p); e != nil {
				return e
			}
		}
		if e := command("systemctl", "daemon-reload"); e != nil {
			return e
		}
		if purge {
			if e := os.RemoveAll(stateDir); e != nil {
				return e
			}
			return os.Remove(configPath)
		}
		return nil
	}
	return errors.New("unknown service action, see --help")
}

const (
	scannerUnit  = "/etc/systemd/system/byteterrain-scan@.service"
	socketUnit   = "/etc/systemd/system/byteterrain-scan.socket"
	socketConfig = `[Unit]
Description=ByteTerrain private scan socket
PartOf=byteterrain.service

[Socket]
ListenStream=` + socketPath + `
Accept=yes
SocketUser=root
SocketGroup=byteterrain
SocketMode=0660
RemoveOnStop=yes
MaxConnections=2
`
	scannerConfig = `[Unit]
Description=ByteTerrain filesystem metadata scanner
PartOf=byteterrain-scan.socket

[Service]
User=byteterrain-scan
Group=byteterrain-scan
ExecStart=/usr/local/bin/byteterrain scan-worker
StandardInput=socket
StandardOutput=socket
StandardError=journal
NoNewPrivileges=yes
CapabilityBoundingSet=CAP_DAC_READ_SEARCH
AmbientCapabilities=CAP_DAC_READ_SEARCH
RestrictAddressFamilies=AF_UNIX
ReadOnlyPaths=/
UMask=0077
`
)

func removeScanner() error {
	if _, err := os.Stat(socketUnit); err == nil {
		if err := command("systemctl", "stop", "byteterrain-scan.socket"); err != nil {
			return err
		}
	}
	for _, path := range []string{socketUnit, scannerUnit} {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func configureScanner(enabled bool) error {
	if !enabled {
		return removeScanner()
	}
	if exec.Command("id", "-u", "byteterrain-scan").Run() != nil {
		if err := command("useradd", "--system", "--user-group", "--home-dir", "/nonexistent", "--no-create-home", "--shell", "/usr/sbin/nologin", "byteterrain-scan"); err != nil {
			return err
		}
	}
	if err := atomicWrite(scannerUnit, []byte(scannerConfig), 0644); err != nil {
		return err
	}
	return atomicWrite(socketUnit, []byte(socketConfig), 0644)
}
