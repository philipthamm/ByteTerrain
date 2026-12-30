package main

import (
	"bytes"
	"database/sql"
	"encoding/xml"
	"fmt"
	"hash/fnv"
	"math"
	"path/filepath"
	"strings"
)

type Rect struct{ X, Y, W, H float64 }
type Box struct {
	Rect
	ID                 int64
	Name               string
	Bytes              int64
	Folder             bool
	Group, Color, Path string
	Depth              int
}

var palette = []struct{ name, ext, colors string }{
	{"Video", "mp4 mkv avi webm mov m4v mpg flv", "ff9418 f67a20 ffab46"},
	{"Images", "png jpg jpeg webp svg heic gif raw tif bmp avif", "ffcb45 f6bd37 ffd765"},
	{"Audio", "mp3 ogg wav flac m4a aac", "f47565 e96259 fa9582"},
	{"Documents", "pdf doc docx txt md odt csv xlsx pptx", "62abe5 4396d6 83bff1"},
	{"Archives", "zip tar gz rar zst 7z bz2 xz tgz iso", "d99528 e4a42c c88b29"},
	{"Code", "js ts py go rs java html css cpp c h json yaml sh", "32b9ae 17a39c 55cabe"},
	{"Programs", "exe appimage bin deb rpm apk", "9882db 8873c6 b29dec"},
	{"Databases", "sqlite db sqlite3 sql", "217d92 3495a6 266b84"},
	{"System", "log sys so dll conf ini cache", "8294ab 647993 98a7bc"},
}

func color(name string) (string, string) {
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(name)), ".")
	for _, p := range palette {
		if ext != "" && strings.Contains(" "+p.ext+" ", " "+ext+" ") {
			h := fnv.New32a()
			h.Write([]byte(ext))
			return p.name, "#" + strings.Fields(p.colors)[h.Sum32()%3]
		}
	}
	return "Other", "#b8c2ce"
}
func size(n int64) string {
	f := float64(n)
	for _, u := range []string{"B", "KB", "MB", "GB", "TB", "PB"} {
		if f < 1000 {
			return fmt.Sprintf("%.1f %s", f, u)
		}
		f /= 1000
	}
	return fmt.Sprintf("%.1f EB", f)
}

// Add items to a strip while the worst aspect ratio improves.
func squarify(items []Box, r Rect, total int64) {
	scale := r.W * r.H / float64(total)
	for len(items) > 0 {
		side := math.Min(r.W, r.H)
		sum, best := 0., math.Inf(1)
		k := 0
		for _, b := range items {
			s := sum + float64(b.Bytes)*scale
			ratio := math.Max(side*side*float64(items[0].Bytes)*scale/(s*s), s*s/(side*side*float64(b.Bytes)*scale))
			if ratio > best {
				break
			}
			sum, best = s, ratio
			k++
		}
		if k == 0 || side <= 0 {
			return
		}
		thickness := sum / side
		offset := 0.
		for i := range items[:k] {
			b := &items[i]
			length := scale * float64(b.Bytes) / thickness
			if r.W >= r.H {
				b.Rect = Rect{r.X, r.Y + offset, thickness, length}
			} else {
				b.Rect = Rect{r.X + offset, r.Y, length, thickness}
			}
			offset += length
		}
		if r.W >= r.H {
			r.X += thickness
			r.W -= thickness
		} else {
			r.Y += thickness
			r.H -= thickness
		}
		items = items[k:]
	}
}
func layout(db *sql.DB, id int64, w, h float64) ([]Box, error) {
	out := []Box{}
	var visit func(int64, string, Rect, int) error
	visit = func(parent int64, path string, r Rect, depth int) error {
		var total int64
		if e := db.QueryRow("SELECT coalesce(sum(bytes),0) FROM nodes WHERE parent=?", parent).Scan(&total); e != nil || total == 0 {
			return e
		}
		rows, e := db.Query("SELECT id,name,bytes,folder FROM nodes WHERE parent=? AND bytes>0 ORDER BY bytes DESC,id LIMIT 1200", parent)
		if e != nil {
			return e
		}
		defer rows.Close()
		var items []Box
		left := total
		for rows.Next() {
			var b Box
			if e = rows.Scan(&b.ID, &b.Name, &b.Bytes, &b.Folder); e != nil {
				return e
			}
			if len(items) > 0 && r.W*r.H*float64(b.Bytes)/float64(total) < 55 {
				break
			}
			b.Path = filepath.Join(path, b.Name)
			b.Depth = depth
			if !b.Folder {
				b.Group, b.Color = color(b.Name)
			}
			items = append(items, b)
			left -= b.Bytes
		}
		rows.Close()
		if e = rows.Err(); e != nil {
			return e
		}
		if left > 0 {
			items = append(items, Box{Name: "Small files", Path: filepath.Join(path, "Small files"), Bytes: left, Group: "Other", Color: "#b8c2ce", Depth: depth})
		}
		squarify(items, r, total)
		for _, b := range items {
			out = append(out, b)
			if b.Folder && depth < 5 && b.W > 32 && b.H > 32 && len(out) < 4000 {
				if e := visit(b.ID, b.Path, Rect{b.X + 3, b.Y + 3, b.W - 6, b.H - 6}, depth+1); e != nil {
					return e
				}
			}
		}
		return nil
	}
	err := visit(id, "", Rect{0, 0, w, h}, 0)
	return out, err
}
func escape(s string) string { var b bytes.Buffer; xml.EscapeText(&b, []byte(s)); return b.String() }
func svg(t Target, r Result, boxes []Box) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1640 1010" font-family="sans-serif" fill="#202732"><rect width="100%%" height="100%%" fill="#fff"/><text x="20" y="46" font-size="30" font-weight="bold">Byte<tspan fill="#994000">Terrain</tspan></text><text x="1620" y="44" text-anchor="end">%s · %s · %d files · %s UTC</text><g transform="translate(20 78)">`, escape(t.Path), size(r.Bytes), r.Files, r.Time.Format("2006-01-02 15:04"))
	for _, v := range boxes {
		col := v.Color
		if v.Folder {
			col = "#e5e9ee"
		}
		fmt.Fprintf(&b, `<rect x="%.3f" y="%.3f" width="%.3f" height="%.3f" fill="%s" stroke="white" rx="2"><title>%s · %s</title></rect>`, v.X, v.Y, v.W, v.H, col, escape(filepath.Join(t.Path, v.Path)), size(v.Bytes))
	}
	b.WriteString("</g></svg>")
	return b.Bytes()
}
