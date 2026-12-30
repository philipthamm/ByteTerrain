package main

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"
	"github.com/spf13/pflag"
)

var version = "dev"

type Target struct{ Path, Mount string }
type Config struct {
	Targets                []Target
	Host, Output, Interval string
	Port, Keep, HTTPSPort  int
	TLSCert, TLSKey        string
	Exclude                []string
	NoSchedule, FullScan   bool
}

func (c Config) address() string     { return net.JoinHostPort(c.Host, fmt.Sprint(c.Port)) }
func (t Target) key() string         { return fmt.Sprintf("%x", sha256.Sum256([]byte(t.Path)))[:16] }
func (c Config) dir(t Target) string { return filepath.Join(c.Output, t.key()) }

func main() {
	log.SetFlags(0)
	if e := run(os.Args[1:]); e != nil {
		log.Fatal(e)
	}
}
func run(a []string) error {
	var c Config
	f := pflag.NewFlagSet("byteterrain", pflag.ContinueOnError)
	f.StringVar(&c.Host, "host", "0.0.0.0", "HTTP listening address")
	f.IntVar(&c.Port, "port", 8080, "HTTP port")
	f.IntVar(&c.HTTPSPort, "https-port", 0, "Additional HTTPS port for PWA installation")
	f.StringVar(&c.TLSCert, "tls-cert", "", "PEM server certificate chain")
	f.StringVar(&c.TLSKey, "tls-key", "", "PEM private key")
	f.StringVar(&c.Interval, "interval", "1h", "Scan interval (minimum 1m)")
	f.BoolVar(&c.FullScan, "full-scan", false, "Use a separate systemd worker to scan protected directories (service install only)")
	f.BoolVar(&c.NoSchedule, "no-schedule", false, "Disable periodic scans")
	f.StringVar(&c.Output, "output", "./byteterrain-data", "Private report and index directory")
	f.IntVar(&c.Keep, "keep", 30, "Reports per target")
	f.StringArrayVar(&c.Exclude, "exclude", nil, "Exclude basename or relative path glob (repeatable)")
	help := func() {
		fmt.Println(`ByteTerrain · Linux storage explorer

  byteterrain scan PATH... [options]
  byteterrain serve PATH... [options]
  byteterrain service install PATH... [options]
  byteterrain service start|stop|restart|status|logs|uninstall [--purge]
  byteterrain --version

The web interface has no authentication. Use a trusted network.`)
		f.PrintDefaults()
	}
	if len(a) == 0 || a[0] == "--help" || a[0] == "-h" {
		help()
		return nil
	}
	if a[0] == "--version" {
		fmt.Println(version)
		return nil
	}
	if a[0] == "daemon" || a[0] == "scan-worker" {
		b, e := os.ReadFile(configPath)
		if e != nil {
			return e
		}
		if e = toml.Unmarshal(b, &c); e != nil {
			return e
		}
	} else {
		args := a[1:]
		switch a[0] {
		case "service":
			if len(args) == 0 || args[0] == "--help" {
				help()
				return nil
			}
			if args[0] != "install" {
				return service(args)
			}
			args = args[1:]
			c.Output = stateDir
		case "scan", "serve":
		default:
			return errors.New("unknown command, see --help")
		}
		if e := f.Parse(args); errors.Is(e, pflag.ErrHelp) {
			help()
			return nil
		} else if e != nil {
			return e
		}
		if c.FullScan && a[0] != "service" {
			return errors.New("--full-scan requires service install")
		}
		if a[0] == "service" && f.Changed("output") {
			return errors.New("the service uses " + stateDir)
		}
		for _, p := range f.Args() {
			path, e := filepath.Abs(p)
			if e != nil {
				return e
			}
			path, e = filepath.EvalSymlinks(path)
			if e != nil {
				return e
			}
			info, e := os.Stat(path)
			if e != nil {
				return e
			}
			if !info.IsDir() {
				return fmt.Errorf("%s is not a directory", path)
			}
			m, e := mount(path)
			if e != nil {
				return e
			}
			c.Targets = append(c.Targets, Target{path, m})
		}
	}
	if len(c.Targets) == 0 {
		return errors.New("specify at least one directory")
	}
	if a[0] == "scan-worker" {
		if !c.FullScan || c.Output != stateDir {
			return errors.New("full scanning is disabled")
		}
		return worker(c, os.Stdin, os.Stdout)
	}
	if c.Keep < 1 || c.Port < 1 || c.Port > 65535 {
		return errors.New("invalid retention or port")
	}
	if c.HTTPSPort != 0 || c.TLSCert != "" || c.TLSKey != "" {
		if c.HTTPSPort < 1 || c.HTTPSPort > 65535 || c.HTTPSPort == c.Port || c.TLSCert == "" || c.TLSKey == "" {
			return errors.New("use a distinct --https-port with --tls-cert and --tls-key")
		}
		for _, p := range []*string{&c.TLSCert, &c.TLSKey} {
			abs, e := filepath.Abs(*p)
			if e != nil {
				return e
			}
			*p = abs
		}
		if _, e := tls.LoadX509KeyPair(c.TLSCert, c.TLSKey); e != nil {
			return e
		}
	}
	if !validInterval(c.Interval) {
		return errors.New("invalid interval, use 1m or longer")
	}
	for _, p := range c.Exclude {
		if _, e := filepath.Match(p, ""); e != nil {
			return e
		}
	}
	if a[0] == "service" {
		return install(c, f.Changed("interval") || f.Changed("no-schedule"))
	}
	if e := os.MkdirAll(c.Output, 0700); e != nil {
		return e
	}
	path, e := filepath.Abs(c.Output)
	if e != nil {
		return e
	}
	c.Output, e = filepath.EvalSymlinks(path)
	if e != nil {
		return e
	}
	for _, t := range c.Targets {
		if within(c.Output, t.Path) {
			return errors.New("scan target is inside output directory")
		}
	}
	if a[0] == "scan" {
		for _, t := range c.Targets {
			r, e := scan(context.Background(), c, t, &Progress{})
			if e != nil {
				return e
			}
			fmt.Printf("%s · %d files · %s · %d skipped\n", filepath.Join(c.dir(t), r.Report), r.Files, size(r.Bytes), r.Skipped)
		}
		return nil
	}
	return serve(c, f.Changed("interval") || f.Changed("no-schedule"))
}
func validInterval(s string) bool { d, e := time.ParseDuration(s); return e == nil && d >= time.Minute }
func within(base, path string) bool {
	return base == path || strings.HasPrefix(path, strings.TrimSuffix(base, "/")+"/")
}
func atomicWrite(path string, b []byte, mode os.FileMode) error {
	f, e := os.CreateTemp(filepath.Dir(path), ".bt-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if _, e = f.Write(b); e == nil {
		e = f.Chmod(mode)
	}
	if err := f.Close(); e == nil {
		e = err
	}
	if e != nil {
		return e
	}
	return os.Rename(f.Name(), path)
}
