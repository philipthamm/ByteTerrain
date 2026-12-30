package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"
)

//go:embed web/*
var assets embed.FS

type treeNode struct {
	ID, Bytes   int64
	Name, Color string
	Folder      bool
}

type TargetState struct {
	Path string
	Result
	Error   string
	Reports []string
}
type State struct {
	Targets               []TargetState
	Active                int
	Interval              string
	Next, Started         time.Time
	Files, Bytes, Skipped int64
}
type server struct {
	sync.Mutex
	c        Config
	state    State
	progress *Progress
	cancel   context.CancelFunc
}

func (s *server) schedule() {
	s.state.Next = time.Time{}
	if s.state.Interval != "" && s.cancel == nil {
		d, _ := time.ParseDuration(s.state.Interval)
		s.state.Next = time.Now().Add(d)
	}
}
func (s *server) start(i int) bool {
	if s.cancel != nil {
		return false
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.state.Next = time.Time{}
	s.state.Active = i
	s.state.Started = time.Now()
	s.progress = &Progress{}
	go s.work(ctx, i)
	return true
}
func (s *server) work(ctx context.Context, i int) {
	defer func() {
		s.Lock()
		defer s.Unlock()
		s.cancel()
		s.cancel = nil
		s.state.Active = -1
		s.schedule()
	}()
	for j, t := range s.c.Targets {
		if i >= 0 && i != j {
			continue
		}
		if ctx.Err() != nil {
			return
		}
		s.Lock()
		s.state.Active = j
		s.state.Started = time.Now()
		s.state.Targets[j].Error = ""
		p := &Progress{}
		s.progress = p
		s.Unlock()
		r, e := scan(ctx, s.c, t, p)
		s.Lock()
		if e == nil {
			s.state.Targets[j] = TargetState{t.Path, r, "", reports(s.c.dir(t))}
		} else if ctx.Err() == nil {
			log.Printf("Scan %q: %v", t.Path, e)
			s.state.Targets[j].Error = e.Error()
		}
		s.Unlock()
	}
}
func (s *server) newState() []byte {
	s.Lock()
	defer s.Unlock()
	if p := s.progress; p != nil {
		s.state.Files = p.Files.Load()
		s.state.Bytes = p.Bytes.Load()
		s.state.Skipped = p.Skipped.Load()
	}
	b, _ := json.Marshal(s.state)
	return b
}
func (s *server) events(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	rc := http.NewResponseController(w)
	for {
		rc.SetWriteDeadline(time.Now().Add(10 * time.Second))
		if _, e := fmt.Fprintf(w, "data: %s\n\n", s.newState()); e != nil {
			return
		}
		if rc.Flush() != nil {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
		}
	}
}
func (s *server) api(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	i, e := strconv.Atoi(q.Get("target"))
	if e != nil || i < 0 || i >= len(s.c.Targets) {
		http.Error(w, "Invalid target", 400)
		return
	}
	dir := s.c.dir(s.c.Targets[i])
	switch r.URL.Path {
	case "/api/scan", "/api/cancel", "/api/settings":
		if r.Method != "POST" || r.Header.Get("X-ByteTerrain") != "1" {
			http.Error(w, "POST required", 405)
			return
		}
		s.Lock()
		defer s.Unlock()
		switch r.URL.Path {
		case "/api/scan":
			if !s.start(i) {
				http.Error(w, "Scan already running", 409)
				return
			}
		case "/api/cancel":
			if s.cancel != nil {
				s.cancel()
			}
		case "/api/settings":
			v := q.Get("interval")
			if v != "" && !validInterval(v) {
				http.Error(w, "Use 1m or longer", 400)
				return
			}
			if e := atomicWrite(filepath.Join(s.c.Output, "interval"), []byte(v), 0600); e != nil {
				http.Error(w, "Cannot save settings", 500)
				return
			}
			s.state.Interval = v
			s.schedule()
		}
		w.WriteHeader(204)
	case "/api/report":
		name := q.Get("name")
		if !slices.Contains(reports(dir), name) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Header().Set("Content-Disposition", "attachment")
		http.ServeFile(w, r, filepath.Join(dir, name))
	case "/api/map", "/api/tree":
		id, err := strconv.ParseInt(q.Get("id"), 10, 64)
		if q.Get("id") == "" {
			id, err = 0, nil
		}
		if err != nil || id < 0 {
			http.Error(w, "Invalid folder", 400)
			return
		}
		width, _ := strconv.Atoi(q.Get("width"))
		height, _ := strconv.Atoi(q.Get("height"))
		db, res, e := index(dir)
		if e != nil {
			http.Error(w, "No scan yet", 404)
			return
		}
		defer db.Close()
		if q.Get("report") != res.Report {
			http.Error(w, "Report changed", 409)
			return
		}
		if r.URL.Path == "/api/tree" {
			offset, err := strconv.Atoi(q.Get("offset"))
			if err != nil || offset < 0 {
				http.Error(w, "Invalid offset", 400)
				return
			}
			rows, err := db.QueryContext(r.Context(), "SELECT id,name,bytes,folder FROM nodes WHERE parent=? ORDER BY bytes DESC,id LIMIT 101 OFFSET ?", id, offset)
			if err != nil {
				http.Error(w, "Cannot load folder", 500)
				return
			}
			defer rows.Close()
			nodes := []treeNode{}
			for rows.Next() {
				var node treeNode
				if err = rows.Scan(&node.ID, &node.Name, &node.Bytes, &node.Folder); err != nil {
					http.Error(w, "Cannot read entry", 500)
					return
				}
				if !node.Folder {
					_, node.Color = color(node.Name)
				}
				nodes = append(nodes, node)
			}
			if rows.Err() != nil {
				http.Error(w, "Cannot read folder", 500)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]any{"items": nodes[:min(len(nodes), 100)], "more": len(nodes) > 100})
			return
		}
		wMap, hMap := float64(max(240, min(2400, width))), float64(max(160, min(1800, height)))
		boxes, e := layout(db, id, wMap, hMap)
		if focus, err := strconv.ParseInt(q.Get("focus"), 10, 64); e == nil && err == nil && focus > 0 && !slices.ContainsFunc(boxes, func(b Box) bool { return b.ID == focus && b.W >= 8 && b.H >= 8 }) {
			items, err := detail(db, id, focus, wMap, hMap)
			if err != nil {
				http.Error(w, "Invalid selection", 400)
				return
			}
			if len(items) > 0 {
				boxes = items
				w.Header().Set("X-ByteTerrain-View", "detail")
			}
		}
		if e != nil {
			http.Error(w, "Cannot load map", 500)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(boxes)
	default:
		http.NotFound(w, r)
	}
}
func (s *server) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /events", s.events)
	mux.HandleFunc("GET /app-config.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]int{"httpsPort": s.c.HTTPSPort})
	})
	// Offer only the public root if the configured chain includes a self-signed CA.
	if s.c.HTTPSPort > 0 {
		if pair, e := tls.LoadX509KeyPair(s.c.TLSCert, s.c.TLSKey); e == nil && len(pair.Certificate) > 1 {
			root, e := x509.ParseCertificate(pair.Certificate[len(pair.Certificate)-1])
			if e == nil && root.IsCA && root.CheckSignatureFrom(root) == nil {
				mux.HandleFunc("GET /byteterrain-ca.crt", func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/x-x509-ca-cert")
					w.Header().Set("Content-Disposition", "attachment; filename=byteterrain-ca.crt")
					w.Write(root.Raw)
				})
			}
		}
	}
	mux.HandleFunc("/api/", s.api)
	static, _ := fs.Sub(assets, "web")
	mux.Handle("/", http.FileServerFS(static))
	cross := http.NewCrossOriginProtection().Handler(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; object-src 'none'")
		w.Header().Set("Cache-Control", "no-store")
		if r.URL.Path == "/manifest.webmanifest" {
			w.Header().Set("Content-Type", "application/manifest+json")
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		cross.ServeHTTP(w, r)
	})
}
func serve(c Config, override bool) error {
	s := &server{c: c, state: State{Active: -1, Interval: c.Interval}}
	if c.NoSchedule {
		s.state.Interval = ""
	}
	path := filepath.Join(c.Output, "interval")
	if b, e := os.ReadFile(path); !override && e == nil && (len(b) == 0 || validInterval(string(b))) {
		s.state.Interval = string(b)
	}
	if override {
		if e := atomicWrite(path, []byte(s.state.Interval), 0600); e != nil {
			return e
		}
	}
	for _, t := range c.Targets {
		dir := c.dir(t)
		db, res, e := index(dir)
		if e == nil {
			db.Close()
		}
		s.state.Targets = append(s.state.Targets, TargetState{t.Path, res, "", reports(dir)})
	}
	if s.state.Interval != "" {
		s.Lock()
		s.start(-1)
		s.Unlock()
	}
	go func() {
		for range time.Tick(time.Second) {
			s.Lock()
			if !s.state.Next.IsZero() && time.Now().After(s.state.Next) {
				s.start(-1)
			}
			s.Unlock()
		}
	}()
	log.Printf("ByteTerrain http://%s · unauthenticated, trusted networks only", c.address())
	srv := http.Server{Addr: c.address(), Handler: s.handler(), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
	if c.HTTPSPort == 0 {
		return srv.ListenAndServe()
	}
	secure := http.Server{Addr: net.JoinHostPort(c.Host, fmt.Sprint(c.HTTPSPort)), Handler: srv.Handler, ReadHeaderTimeout: srv.ReadHeaderTimeout, IdleTimeout: srv.IdleTimeout}
	listener, err := net.Listen("tcp", secure.Addr)
	if err != nil {
		return err
	}
	defer listener.Close()
	log.Printf("ByteTerrain https://%s", secure.Addr)
	failures := make(chan error, 2)
	go func() { failures <- secure.ServeTLS(listener, c.TLSCert, c.TLSKey) }()
	go func() { failures <- srv.ListenAndServe() }()
	return <-failures
}
