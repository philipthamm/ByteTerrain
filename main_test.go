package main

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func must(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func fixture(t *testing.T) (Config, Target) {
	path := t.TempDir()
	m, e := mount(path)
	must(t, e)
	return Config{Output: filepath.Join(path, "output"), Keep: 2, Exclude: []string{"*.tmp"}}, Target{path, m}
}
func TestScanner(t *testing.T) {
	c, target := fixture(t)
	nested := filepath.Join(target.Path, "pictures")
	must(t, os.Mkdir(nested, 0700))
	file := filepath.Join(nested, "A<&>.jpg")
	must(t, os.WriteFile(file, []byte("test"), 0600))
	must(t, os.Truncate(file, 1<<30))
	must(t, os.Link(file, filepath.Join(nested, "another.jpg")))
	must(t, os.Symlink(file, filepath.Join(nested, "link")))
	must(t, os.WriteFile(filepath.Join(nested, "x.tmp"), []byte("skip"), 0600))
	var st unix.Stat_t
	must(t, unix.Stat(file, &st))
	var r Result
	for range 3 {
		var e error
		r, e = scan(t.Context(), c, target, &Progress{})
		must(t, e)
		if r.Files != 1 || r.Bytes != st.Blocks*512 || r.Skipped != 0 {
			t.Fatal(r)
		}
	}
	dir := c.dir(target)
	if len(reports(dir)) != 2 {
		t.Fatal(reports(dir))
	}
	b, e := os.ReadFile(filepath.Join(dir, r.Report))
	must(t, e)
	var v struct {
		XMLName xml.Name `xml:"svg"`
	}
	must(t, xml.Unmarshal(b, &v))
	db, res, e := index(dir)
	must(t, e)
	defer db.Close()
	if res.Report != r.Report {
		t.Fatal(res)
	}
	boxes, e := layout(db, 0, 900, 450)
	must(t, e)
	if len(boxes) != 2 || boxes[1].Group != "Images" {
		t.Fatal(boxes)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, e = scan(ctx, c, target, &Progress{}); e == nil {
		t.Fatal("canceled scan succeeded")
	}
	target.Mount = "/missing"
	if _, e = scan(t.Context(), c, target, &Progress{}); e == nil {
		t.Fatal("missing mount accepted")
	}
	if reports(dir)[0] != r.Report {
		t.Fatal("previous report lost")
	}
}
func TestLayout(t *testing.T) {
	for _, ext := range []string{"png", "txt", "mp4", "gz", "go", "sqlite", "log", "bin", "wav", "other"} {
		group, col := color("one." + ext)
		g, b := color("two." + strings.ToUpper(ext))
		if group != g || col != b {
			t.Fatal(ext)
		}
	}
	a := []Box{{Bytes: 70}, {Bytes: 20}, {Bytes: 10}}
	squarify(a, Rect{0, 0, 120, 90}, 100)
	for _, b := range a {
		if math.Abs(b.W*b.H-108*float64(b.Bytes)) > .001 || b.X+b.W > 120.01 || b.Y+b.H > 90.01 {
			t.Fatal(b)
		}
	}
}
func TestLargeFolder(t *testing.T) {
	c, target := fixture(t)
	for i := range 1600 {
		must(t, os.WriteFile(filepath.Join(target.Path, fmt.Sprint(i)), []byte("x"), 0600))
	}
	r, e := scan(t.Context(), c, target, &Progress{})
	must(t, e)
	db, _, e := index(c.dir(target))
	must(t, e)
	defer db.Close()
	a, e := layout(db, 0, 800, 400)
	must(t, e)
	var total int64
	for _, b := range a {
		total += b.Bytes
	}
	if total != r.Bytes || len(a) > 1201 || r.Files != 1600 {
		t.Fatal(total, len(a), r)
	}
}
func TestAPI(t *testing.T) {
	c, target := fixture(t)
	c.Targets = []Target{target}
	must(t, os.MkdirAll(c.Output, 0700))
	s := &server{c: c}
	h := s.handler()
	for _, tc := range []struct {
		path string
		want int
	}{
		{"settings?target=0&interval=30s", 400}, {"settings?target=0&interval=2h", 204}, {"scan?target=1", 400}, {"report?target=0&name=../LICENSE", 404}, {"report?target=-1", 400}} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/api/"+tc.path, nil)
		req.Header.Set("X-ByteTerrain", "1")
		h.ServeHTTP(w, req)
		if w.Code != tc.want {
			t.Fatal(tc, w.Code)
		}
	}
	if time.Until(s.state.Next) < 119*time.Minute {
		t.Fatal(s.state.Next)
	}
	for _, path := range []string{"/", "/app.js", "/icon.svg"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 {
			b, _ := io.ReadAll(w.Body)
			t.Fatal(path, string(b))
		}
	}
}

func TestAlignedBand(t *testing.T) {
	var data []Box
	var total int64
	for i := range 45 {
		n := int64(100 + i%4)
		data = append(data, Box{Bytes: n, Color: "#aaa", Name: fmt.Sprint(i)})
		total += n
	}
	data = append(data, Box{Bytes: 3000, Color: "#bbb"})
	total += 3000
	boxes := arrange(data, Rect{0, 0, 660, 730}, total, "")
	if len(boxes) != 46 {
		t.Fatal(len(boxes))
	}
	for i, b := range boxes[:45] {
		if b.X != boxes[i%9].X || b.W != boxes[i%9].W || b.Y != boxes[i/9*9].Y {
			t.Fatalf("misaligned tile %d: %+v", i, b)
		}
	}
	checkCoverage(t, boxes, 660*730, total)
}
func checkCoverage(t *testing.T, boxes []Box, area float64, total int64) {
	t.Helper()
	for i, a := range boxes {
		area -= a.W * a.H
		total -= a.Bytes
		for _, b := range boxes[:i] {
			if a.X < b.X+b.W && b.X < a.X+a.W && a.Y < b.Y+b.H && b.Y < a.Y+a.H {
				t.Fatalf("overlap %+v %+v", a, b)
			}
		}
	}
	if total != 0 || area != 0 {
		t.Fatal(total, area)
	}
}
func TestGroupedTiles(t *testing.T) {
	for _, n := range []int{7, 29, 127} {
		a := make([]Box, n)
		for i := range a {
			a[i] = Box{Bytes: 10, Color: "#aaa"}
		}
		boxes := arrange(a, Rect{0, 0, 480, 600}, int64(n)*10, "")
		checkCoverage(t, boxes, 480*600, int64(n)*10)
	}
	var small []Box
	for i := range 2000 {
		small = append(small, Box{Bytes: 1, Color: []string{"#111", "#222"}[i%2]})
	}
	boxes := arrange(small, Rect{0, 0, 600, 400}, 2000, "")
	if len(boxes) != 2 || boxes[0].Color == boxes[1].Color {
		t.Fatal(boxes)
	}
	checkCoverage(t, boxes, 600*400, 2000)
}

func TestTreeAndGroupedSelection(t *testing.T) {
	c, target := fixture(t)
	c.Targets = []Target{target}
	for i := range 215 {
		must(t, os.WriteFile(filepath.Join(target.Path, fmt.Sprintf("item%d.png", i)), []byte("sample"), 0600))
	}
	r, e := scan(t.Context(), c, target, &Progress{})
	must(t, e)
	handler := (&server{c: c}).handler()
	query := func(route string, code int) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", "/api/"+route, nil))
		if w.Code != code {
			t.Fatal(w.Code, w.Body.String())
		}
		return w
	}
	query("tree?target=0&id=0&report=old&offset=0", 409)
	query("tree?target=0&id=0&report="+r.Report+"&offset=-1", 400)
	var page struct {
		Items []treeNode
		More  bool
	}
	must(t, json.Unmarshal(query("tree?target=0&id=0&report="+r.Report+"&offset=200", 200).Body.Bytes(), &page))
	if len(page.Items) != 15 || page.More {
		t.Fatal(page)
	}
	chosen := page.Items[0]
	m := query(fmt.Sprintf("map?target=0&id=0&width=240&height=160&report=%s&focus=%d", r.Report, chosen.ID), 200)
	var data []Box
	must(t, json.Unmarshal(m.Body.Bytes(), &data))
	if m.Header().Get("X-ByteTerrain-View") != "detail" || len(data) == 0 || data[0].ID != chosen.ID || data[0].Bytes != chosen.Bytes {
		t.Fatal(data)
	}
}
