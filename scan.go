package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/sys/unix"
	_ "modernc.org/sqlite"
)

type Progress struct{ Files, Bytes, Skipped atomic.Int64 }
type Result struct {
	Files, Bytes, Skipped, Total, Free int64
	Report                             string
	Time                               time.Time
}

func mount(path string) (string, error) {
	b, e := os.ReadFile("/proc/self/mountinfo")
	if e != nil {
		return "", e
	}
	best := ""
	for line := range strings.Lines(string(b)) {
		f := strings.Fields(line)
		if len(f) < 6 {
			continue
		}
		p := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, "\\").Replace(f[4])
		if within(p, path) && len(p) > len(best) {
			best = p
		}
	}
	if best == "" {
		return "", errors.New("mount unavailable")
	}
	return best, nil
}

type walker struct {
	context.Context
	*Progress
	config Config
	target Target
	emit   func(scanEntry) error
	seen   map[uint64]bool
	next   int64
}

func (w *walker) skip(path string, e error) {
	if w.Skipped.Add(1) <= 10 {
		log.Printf("Skipping %q: %v", path, e)
	}
}
func (w *walker) excluded(path string) bool {
	if path == w.config.Output {
		return true
	}
	if len(w.config.Exclude) == 0 {
		return false
	}
	rel, _ := filepath.Rel(w.target.Path, path)
	for _, p := range w.config.Exclude {
		name := filepath.Base(path)
		if strings.Contains(p, "/") {
			name = rel
		}
		if ok, _ := filepath.Match(p, name); ok {
			return true
		}
	}
	return false
}

// Traverse using directory descriptors. Never open file contents or cross a mount.
func (w *walker) walk(dir *os.File, id int64) (int64, error) {
	defer dir.Close()
	var total int64
	for {
		entries, err := dir.ReadDir(256)
		for _, entry := range entries {
			if e := w.Err(); e != nil {
				return 0, e
			}
			name := entry.Name()
			path := filepath.Join(dir.Name(), name)
			if w.excluded(path) {
				continue
			}
			var st unix.Stat_t
			fd := int(dir.Fd())
			if e := unix.Fstatat(fd, name, &st, unix.AT_SYMLINK_NOFOLLOW); e != nil {
				w.skip(path, e)
				continue
			}
			w.next++
			child := w.next
			var n int64
			folder := false
			switch st.Mode & unix.S_IFMT {
			case unix.S_IFDIR:
				folder = true
				sub, e := unix.Openat2(fd, name, &unix.OpenHow{Flags: unix.O_DIRECTORY | unix.O_RDONLY | unix.O_CLOEXEC, Resolve: unix.RESOLVE_NO_XDEV | unix.RESOLVE_NO_SYMLINKS})
				if errors.Is(e, unix.EXDEV) {
					continue
				}
				if errors.Is(e, unix.ENOSYS) {
					return 0, errors.New("openat2 requires Linux 5.6 or newer")
				}
				if e != nil {
					w.skip(path, e)
					continue
				}
				n, e = w.walk(os.NewFile(uintptr(sub), path), child)
				if e != nil {
					return 0, e
				}
			case unix.S_IFREG:
				if st.Nlink > 1 {
					if w.seen[st.Ino] {
						continue
					}
					w.seen[st.Ino] = true
				}
				n = st.Blocks * 512
				w.Files.Add(1)
				w.Bytes.Add(n)
			default:
				continue
			}
			if e := w.emit(scanEntry{child, id, strings.ToValidUTF8(name, "�"), n, folder}); e != nil {
				return 0, e
			}
			total += n
		}
		if err == io.EOF {
			return total, nil
		}
		if err != nil {
			if id == 0 {
				return 0, err
			}
			w.skip(dir.Name(), err)
			return total, nil
		}
	}
}
func reports(dir string) []string {
	files, _ := os.ReadDir(dir)
	var names []string
	for _, f := range files {
		if f.Type().IsRegular() && strings.HasPrefix(f.Name(), "ByteTerrain_") && strings.HasSuffix(f.Name(), ".svg") {
			names = append(names, f.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	return names
}
func database(path, mode string) (*sql.DB, error) {
	u := url.URL{Scheme: "file", Path: path, RawQuery: "mode=" + mode}
	db, e := sql.Open("sqlite", u.String())
	if e == nil {
		db.SetMaxOpenConns(1)
	}
	return db, e
}
func index(dir string) (*sql.DB, Result, error) {
	var r Result
	db, e := database(filepath.Join(dir, "latest.db"), "ro")
	if e != nil {
		return nil, r, e
	}
	var b []byte
	if e = db.QueryRow("SELECT data FROM summary").Scan(&b); e == nil {
		e = json.Unmarshal(b, &r)
	}
	if e != nil {
		db.Close()
		return nil, r, e
	}
	return db, r, nil
}

type scanEntry struct {
	ID, Parent int64
	Name       string
	Bytes      int64
	Folder     bool
}

func collect(ctx context.Context, c Config, t Target, p *Progress, emit func(scanEntry) error) (Result, error) {
	var r Result
	check := func() error {
		path, e := filepath.EvalSymlinks(t.Path)
		if e != nil || path != t.Path {
			return errors.New("target unavailable")
		}
		m, e := mount(path)
		if e != nil || m != t.Mount {
			return errors.New("mount unavailable")
		}
		return nil
	}
	if e := check(); e != nil {
		return r, e
	}
	w := walker{ctx, p, c, t, emit, map[uint64]bool{}, 0}
	fd, e := unix.Openat2(unix.AT_FDCWD, t.Path, &unix.OpenHow{Flags: unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC, Resolve: unix.RESOLVE_NO_SYMLINKS})
	if e != nil {
		return r, fmt.Errorf("openat2 on scan target: %w", e)
	}
	var stat unix.Statfs_t
	if e = unix.Fstatfs(fd, &stat); e != nil {
		unix.Close(fd)
		return r, e
	}
	if stat.Type == unix.PROC_SUPER_MAGIC || stat.Type == unix.SYSFS_MAGIC || stat.Type == unix.DEBUGFS_MAGIC {
		unix.Close(fd)
		return r, errors.New("virtual filesystem")
	}
	_, e = w.walk(os.NewFile(uintptr(fd), t.Path), 0)
	if e != nil {
		return r, e
	}
	if e = check(); e != nil {
		return r, e
	}
	return Result{Files: p.Files.Load(), Bytes: p.Bytes.Load(), Skipped: p.Skipped.Load(), Total: int64(stat.Blocks) * stat.Bsize, Free: int64(stat.Bfree) * stat.Bsize}, nil
}

func scan(ctx context.Context, c Config, t Target, p *Progress) (Result, error) {
	var r Result
	dir := c.dir(t)
	if e := os.MkdirAll(dir, 0700); e != nil {
		return r, e
	}
	stage, e := os.MkdirTemp(dir, ".scan-")
	if e != nil {
		return r, e
	}
	defer os.RemoveAll(stage)
	tmp := filepath.Join(stage, "index.db")
	db, e := database(tmp, "rwc")
	if e != nil {
		return r, e
	}
	defer db.Close()
	_, e = db.Exec(`PRAGMA journal_mode=OFF; CREATE TABLE nodes(id INTEGER PRIMARY KEY,parent INTEGER,name TEXT,bytes INTEGER,folder INTEGER);CREATE TABLE summary(data BLOB)`)
	if e != nil {
		return r, e
	}
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		return r, e
	}
	defer tx.Rollback()
	stmt, e := tx.Prepare("INSERT INTO nodes VALUES(?,?,?,?,?)")
	if e != nil {
		return r, e
	}
	defer stmt.Close()
	emit := func(item scanEntry) error {
		_, err := stmt.Exec(item.ID, item.Parent, item.Name, item.Bytes, item.Folder)
		return err
	}
	if c.FullScan {
		r, e = remoteScan(ctx, c, t, p, emit)
	} else {
		r, e = collect(ctx, c, t, p, emit)
	}
	if e != nil {
		return r, e
	}
	r.Time = time.Now().UTC()
	r.Report = fmt.Sprintf("ByteTerrain_%s_%s.svg", t.key(), r.Time.Format("20060102_150405.000000000"))
	b, _ := json.Marshal(r)
	if _, e = tx.Exec("INSERT INTO summary VALUES(?)", b); e != nil {
		return r, e
	}
	if _, e = tx.ExecContext(ctx, "CREATE INDEX children ON nodes(parent,bytes DESC,id)"); e != nil {
		return r, e
	}
	if e = tx.Commit(); e != nil {
		return r, e
	}
	boxes, e := layout(db, 0, 1600, 900)
	if e != nil {
		return r, e
	}
	if e = db.Close(); e != nil {
		return r, e
	}
	if m, err := mount(t.Path); err != nil || m != t.Mount {
		return r, errors.New("mount unavailable")
	}
	if e = ctx.Err(); e != nil {
		return r, e
	}
	report := filepath.Join(dir, r.Report)
	if e = atomicWrite(report, svg(t, r, boxes), 0600); e != nil {
		return r, e
	}
	if e = os.Rename(tmp, filepath.Join(dir, "latest.db")); e != nil {
		os.Remove(report)
		return r, e
	}
	for i, name := range reports(dir) {
		if i >= c.Keep {
			if err := os.Remove(filepath.Join(dir, name)); err != nil {
				log.Print(err)
			}
		}
	}
	return r, nil
}
