package main

import (
	"bytes"
	"database/sql"
	"encoding/xml"
	"fmt"
	"hash/fnv"
	"math"
	"path/filepath"
	"sort"
	"strings"

	"github.com/dustin/go-humanize"
)

type Rect struct{ X, Y, W, H float64 }
type Box struct {
	Rect
	ID                 int64
	Name               string
	Bytes              int64
	Folder, Header     bool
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

// Fetch only the part of the tree that can be resolved at this scale.
func children(db *sql.DB, parent int64, path string, r Rect, depth int) ([]Box, error) {
	var total int64
	if e := db.QueryRow("SELECT coalesce(sum(bytes),0) FROM nodes WHERE parent=?", parent).Scan(&total); e != nil || total == 0 {
		return nil, e
	}
	rows, e := db.Query("SELECT id,name,bytes,folder FROM nodes WHERE parent=? AND bytes>0 ORDER BY bytes DESC,id LIMIT 1200", parent)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var items []Box
	left := total
	for rows.Next() {
		var b Box
		if e = rows.Scan(&b.ID, &b.Name, &b.Bytes, &b.Folder); e != nil {
			return nil, e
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
	if e = rows.Err(); e != nil {
		return nil, e
	}
	if left > 0 {
		items = append(items, Box{Name: "Small files", Path: filepath.Join(path, "Small files"), Bytes: left, Group: "Other", Color: "#b8c2ce", Depth: depth})
	}
	squarify(items, r, total)
	return items, nil
}

// Keep one navigable panel per direct directory. Collect its descendants
// without drawing a separate border around every intermediate directory.
func leaves(db *sql.DB, b Box, out *[]Box) error {
	if b.Folder && b.Depth < 5 && b.W > 32 && b.H > 32 && len(*out) < 4000 {
		items, e := children(db, b.ID, b.Path, b.Rect, b.Depth+1)
		if e != nil {
			return e
		}
		for _, child := range items {
			if e = leaves(db, child, out); e != nil {
				return e
			}
		}
		return nil
	}
	if b.Folder {
		b.Folder = false
		b.Group = "Other"
		b.Color = "#e5e9ee"
	}
	*out = append(*out, b)
	return nil
}
func (r Rect) inset(n float64) Rect {
	x, y := math.Round(r.X)+n, math.Round(r.Y)+n
	return Rect{x, y, math.Round(r.X+r.W) - n - x, math.Round(r.Y+r.H) - n - y}
}
func layout(db *sql.DB, id int64, w, h float64) ([]Box, error) {
	bounds := Rect{0, 0, w, h}
	roots, e := children(db, id, "", bounds, 0)
	if e != nil {
		return nil, e
	}
	out := []Box{}
	var total int64
	folders := false
	for _, b := range roots {
		total += b.Bytes
		folders = folders || b.Folder
	}
	if !folders {
		return arrange(roots, bounds, total, ""), nil
	}
	for _, b := range roots {
		b.Rect = b.Rect.inset(0)
		if !b.Folder || b.W < 26 || b.H < 26 {
			out = append(out, b)
			continue
		}
		b.Rect = b.Rect.inset(4)
		b.Header = b.W >= 54 && b.H >= 60
		out = append(out, b)
		var data []Box
		if e = leaves(db, b, &data); e != nil {
			return nil, e
		}
		inner := b.Rect.inset(3)
		if b.Header {
			inner = Rect{b.X + 6, b.Y + 39, b.W - 12, b.H - 45}
		}
		out = append(out, arrange(data, inner, b.Bytes, b.Path)...)
	}
	return out, nil
}

// Pool small entries by color before splitting the space. The cutoff is
// measured in screen area, so drilling into a folder reveals more detail.
func arrange(data []Box, r Rect, total int64, path string) []Box {
	if len(data) == 0 {
		return []Box{}
	}
	scale := r.W * r.H / float64(total)
	groups := map[string]int{}
	var items []Box
	for _, b := range data {
		if len(data) == 1 || float64(b.Bytes)*scale >= 580 {
			items = append(items, b)
			continue
		}
		if i, ok := groups[b.Color]; ok {
			items[i].Bytes += b.Bytes
			continue
		}
		groups[b.Color] = len(items)
		name := "Small entries · " + b.Group
		items = append(items, Box{Depth: b.Depth, Name: name, Path: filepath.Join(path, name), Group: b.Group, Color: b.Color, Bytes: b.Bytes})
	}
	// Sort color families by occupied space, with large tiles first inside each family.
	sums := map[string]int64{}
	for _, b := range items {
		sums[b.Color] += b.Bytes
	}
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if sums[a.Color] != sums[b.Color] {
			return sums[a.Color] > sums[b.Color]
		}
		if a.Color != b.Color {
			return a.Color < b.Color
		}
		if a.Bytes != b.Bytes {
			return a.Bytes > b.Bytes
		}
		return a.Path < b.Path
	})
	grid, rest := gridBand(items, r, total)
	return append(grid, rest...)
}

// Reserve an aligned band for a dominant run of near-equal sizes.
// Each row has its exact share of bytes. Columns snap to common edges.
func gridBand(items []Box, r Rect, total int64) ([]Box, []Box) {
	best, start, end := int64(0), 0, 0
	for i := 0; i < len(items); {
		j := i
		var n int64
		for j < len(items) && items[j].Color == items[i].Color && float64(items[j].Bytes) >= .95*float64(items[i].Bytes) {
			n += items[j].Bytes
			j++
		}
		if j-i >= 6 && n > best {
			best, start, end = n, i, j
		}
		i = j
	}
	if float64(best) < .22*float64(total) {
		tile(items, r, total)
		return nil, items
	}
	count := end - start
	height := r.H * float64(best) / float64(total)
	rows := max(1, min(count, int(math.Sqrt(float64(count)*height/r.W))))
	// Leave incomplete rows to the remaining mosaic unless the grid
	// fills the whole panel. In that case balance the last few rows.
	length := count
	if count != len(items) {
		length -= count % rows
	}
	grid := items[start : start+length : start+length]
	rest := append(append([]Box{}, items[:start]...), items[start+len(grid):]...)
	var used int64
	top := r.Y
	for i := 0; i < rows; i++ {
		row := grid[i*length/rows : (i+1)*length/rows]
		cols := len(row)
		for _, b := range row {
			used += b.Bytes
		}
		bottom := r.Y + math.Round(r.H*float64(used)/float64(total))
		for j := range row {
			x := math.Round(float64(j) * r.W / float64(cols))
			next := math.Round(float64(j+1) * r.W / float64(cols))
			row[j].Rect = Rect{r.X + x, top, next - x, bottom - top}
		}
		top = bottom
	}
	tile(rest, Rect{r.X, top, r.W, r.Y + r.H - top}, total-used)
	return grid, rest
}

// Bisect along the long axis at the boundary nearest half the byte count.
// Snap the shared edge once so adjacent blocks line up at any resolution.
func tile(a []Box, r Rect, total int64) {
	if len(a) == 0 {
		return
	}
	if len(a) == 1 {
		a[0].Rect = r
		return
	}
	n := 1
	sum := a[0].Bytes
	for n < len(a) && sum+a[n].Bytes < total-sum {
		sum += a[n].Bytes
		n++
	}
	left, right := r, r
	fraction := float64(sum) / float64(total)
	if r.W >= r.H {
		left.W = math.Round(r.W * fraction)
		right.X += left.W
		right.W -= left.W
	} else {
		left.H = math.Round(r.H * fraction)
		right.Y += left.H
		right.H -= left.H
	}
	tile(a[:n], left, sum)
	tile(a[n:], right, total-sum)
}
func escape(s string) string { var b bytes.Buffer; xml.EscapeText(&b, []byte(s)); return b.String() }
func shorten(s string, limit int) string {
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return string(runes[:limit-1]) + "…"
}
func svg(t Target, r Result, boxes []Box) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1640 1010" font-family="DejaVu Sans, sans-serif" font-weight="bold" fill="#202732"><rect width="100%%" height="100%%" fill="#fff"/><text x="22" y="48" font-size="32">Byte<tspan fill="#df6700">Terrain</tspan></text><text x="1618" y="46" font-size="18" fill="#515d6b" text-anchor="end">%s · %s · %s files · %s UTC</text><g transform="translate(20 78)">`, escape(shorten(t.Path, 42)), size(r.Bytes), humanize.Comma(r.Files), r.Time.Format("2006-01-02 15:04"))
	for _, v := range boxes {
		col := v.Color
		radius := 2
		if v.Folder {
			col = "#eef2f6"
			radius = 8
		} else {
			v.Rect = v.Rect.inset(1)
		}
		if v.W <= 0 || v.H <= 0 {
			continue
		}
		path := filepath.Join(t.Path, v.Path)
		fmt.Fprintf(&b, `<rect x="%.0f" y="%.0f" width="%.0f" height="%.0f" fill="%s" rx="%d"><title>%s · %s</title></rect>`, v.X, v.Y, v.W, v.H, col, radius, escape(path), size(v.Bytes))
		if v.Header {
			available := v.W - 24
			if v.W >= 180 {
				fmt.Fprintf(&b, `<text x="%.0f" y="%.0f" font-size="18" text-anchor="end" fill="#515d6b">%s</text>`, v.X+v.W-12, v.Y+27, size(v.Bytes))
				available -= 120
			}
			fmt.Fprintf(&b, `<text x="%.0f" y="%.0f" font-size="21">%s</text>`, v.X+12, v.Y+27, escape(shorten(path, int(available/22))))
		}
	}
	b.WriteString("</g></svg>")
	return b.Bytes()
}

// A small entry may disappear into an aggregate in the overview. A detail
// view compares it with nearby siblings of similar size using the same index.
func detail(db *sql.DB, parent, selected int64, w, h float64) ([]Box, error) {
	var n int64
	if e := db.QueryRow("SELECT bytes FROM nodes WHERE parent=? AND id=?", parent, selected).Scan(&n); e != nil {
		return nil, e
	}
	if n == 0 {
		return nil, nil
	}
	rows, e := db.Query(`SELECT id,name,bytes,folder FROM nodes
 WHERE parent=? AND bytes BETWEEN ? AND ? AND (bytes < ? OR id >= ?)
 ORDER BY bytes DESC,id LIMIT 16`, parent, max(1, n/4), n, n, selected)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var items []Box
	var total int64
	for rows.Next() {
		var b Box
		if e = rows.Scan(&b.ID, &b.Name, &b.Bytes, &b.Folder); e != nil {
			return nil, e
		}
		b.Path = b.Name
		if !b.Folder {
			b.Group, b.Color = color(b.Name)
		}
		total += b.Bytes
		items = append(items, b)
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	tile(items, Rect{0, 0, w, h}, total)
	for i := range items {
		items[i].Header = items[i].Folder && items[i].W >= 54 && items[i].H >= 60
	}
	return items, nil
}
