package main

import (
	"bytes"
	"encoding/xml"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMood(t *testing.T) {
	loc := time.FixedZone("UTC+8", 8*3600)
	for _, tc := range []struct {
		hour int
		age  time.Duration
		want string
	}{
		{6, 2 * time.Hour, "walk"},
		{13, 119 * time.Minute, "code"},
		{15, 72 * time.Hour, "play"},
		{18, 71 * time.Hour, "walk"},
		{22, 10 * time.Minute, "sleep"}, // commit was before nightfall
		{0, time.Hour, "late"},
		{2, 5 * time.Minute, "late"},
		{5, 96 * time.Hour, "sleep"},
		{8, -time.Hour, "walk"},
	} {
		now := time.Date(2026, 4, 8, tc.hour, 0, 0, 0, loc)
		a := activity{Latest: now.Add(-tc.age).UTC()}
		if got := a.mood(now); got != tc.want {
			t.Errorf("hour %d, age %v: got %s, want %s", tc.hour, tc.age, got, tc.want)
		}
	}
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func mockSearch(t *testing.T, status int, body string) *http.Client {
	t.Helper()
	return &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		q := r.URL.Query()
		if r.URL.Host != "api.github.com" || r.URL.Path != "/search/commits" || q.Get("q") != "author:example" || q.Get("sort") != "author-date" || q.Get("order") != "desc" || q.Get("per_page") != "1" {
			t.Fatalf("unexpected search %s", r.URL)
		}
		return &http.Response{StatusCode: status, Status: http.StatusText(status), Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
}

func TestActivity(t *testing.T) {
	client := mockSearch(t, 200, `{"total_count":109,"incomplete_results":false,"items":[{"commit":{"author":{"date":"2026-01-02T03:00:00+08:00"}}}]}`)
	a, err := fetchActivity(client, "example")
	if err != nil || a.Commits != 109 || a.Latest.UTC().Hour() != 19 {
		t.Fatalf("got %+v, %v", a, err)
	}
	empty, err := fetchActivity(mockSearch(t, 200, `{"total_count":0,"items":[]}`), "example")
	if err != nil || empty != (activity{}) {
		t.Fatalf("got %+v, %v", empty, err)
	}
}

func TestFailedRefreshPreservesImage(t *testing.T) {
	out := filepath.Join(t.TempDir(), "pet.svg")
	if err := os.WriteFile(out, []byte("previous"), 0644); err != nil {
		t.Fatal(err)
	}
	for _, client := range []*http.Client{
		mockSearch(t, 403, ""),
		mockSearch(t, 200, "invalid JSON"),
		mockSearch(t, 200, `{"total_count":8,"items":[]}`),
		mockSearch(t, 200, `{"total_count":0,"incomplete_results":true}`),
	} {
		if err := run([]string{"-user", "example", "-theme", "mini", "-out", out}, client); err == nil {
			t.Error("expected refresh failure")
		}
		if data, err := os.ReadFile(out); err != nil || string(data) != "previous" {
			t.Fatal("lost the previous image")
		}
	}
}

func checkSVG(t *testing.T, data []byte) {
	t.Helper()
	d := xml.NewDecoder(bytes.NewReader(data))
	ids := map[string]bool{}
	var refs []string
	for {
		token, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		el, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		if el.Name.Local == "script" || el.Name.Local == "foreignObject" {
			t.Errorf("unexpected %s", el.Name.Local)
		}
		for _, attr := range el.Attr {
			switch attr.Name.Local {
			case "id":
				if ids[attr.Value] {
					t.Errorf("duplicate ID %s", attr.Value)
				}
				ids[attr.Value] = true
			case "href":
				if !strings.HasPrefix(attr.Value, "#") {
					t.Errorf("external reference %q", attr.Value)
				}
				refs = append(refs, strings.TrimPrefix(attr.Value, "#"))
			}
		}
	}
	for _, id := range refs {
		if !ids[id] {
			t.Errorf("unresolved #%s", id)
		}
	}
}

func TestRender(t *testing.T) {
	const theme = "mini"
	for _, mode := range []string{"walk", "play", "code", "sleep", "late"} {
		t.Run(theme+"/"+mode, func(t *testing.T) {
			a := activity{Commits: 109}
			b, err := render(a, mode, theme, time.Time{})
			if err != nil {
				t.Fatal(err)
			}
			checkSVG(t, b)
			for _, name := range []string{"sit", "walk", "run", "jump", "sleep"} {
				want := mode != "sleep" || name == "sleep"
				if strings.Contains(string(b), `class="pose-`+name+`"`) != want {
					t.Errorf("unexpected pose list for %s: %s", mode, name)
				}
			}
			for _, s := range []string{"<svg", "Lv.6", "9 of 20", "Activity: " + mode, "prefers-reduced-motion"} {
				if !bytes.Contains(b, []byte(s)) {
					t.Errorf("missing %q", s)
				}
			}
			again, err := render(a, mode, theme, time.Now())
			if err != nil || !bytes.Equal(again, b) {
				t.Error("same inputs should not change the pet")
			}
		})
	}
}

func TestTumbles(t *testing.T) {
	v := view{Mode: "walk", Calendar: &calendar{}}
	timeline := v.timeline()
	for _, leg := range calendarLegs {
		if timeline[leg.depart] != "walk" && timeline[leg.depart] != "run" {
			t.Errorf("missing roll at %d", leg.depart)
		}
		for i := leg.arrive - 6; i < leg.arrive; i++ {
			if timeline[i] != "jump" {
				t.Errorf("missing jump sequence at %d", i)
			}
		}
	}
	for _, name := range []string{"walk", "run"} {
		raw, err := art.ReadFile("design/poses/" + name + ".svg")
		if err != nil {
			t.Fatal(err)
		}
		frames := bytes.Count(raw, []byte(`<g opacity=`))
		if frames != 11 || strings.Count(v.Rolls(), "@keyframes tumble") != frames {
			t.Errorf("roll timing does not match %s (%d drawings)", name, frames)
		}
	}
}

func TestJumpDrawings(t *testing.T) {
	raw, err := art.ReadFile("design/poses/jump.svg")
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []view{{Mode: "walk"}, {Mode: "walk", Calendar: &calendar{}}} {
		css := v.Jumps()
		for _, phase := range []string{"gather", "squash", "spring", "ball", "impact", "splat", "rebound"} {
			if bytes.Count(raw, []byte(`data-jump="`+phase+`"`)) != 1 || !strings.Contains(css, "g[data-jump="+phase+"]") {
				t.Errorf("missing drawing or timing for %s", phase)
			}
		}
	}
}

func TestLevelAndAuto(t *testing.T) {
	now := time.Date(2026, 4, 5, 12, 0, 0, 0, time.UTC)
	for count, level := range map[int]string{0: "Lv.1", 19: "Lv.1", 20: "Lv.2", 40: "Lv.3"} {
		b, err := render(activity{Commits: count}, "auto", "mini", now)
		if err != nil || !bytes.Contains(b, []byte(level)) || !bytes.Contains(b, []byte("Activity: walk")) {
			t.Errorf("unexpected day scene for %d commits", count)
		}
	}
	b, err := render(activity{}, "auto", "mini", now.Add(12*time.Hour))
	if err != nil || !bytes.Contains(b, []byte("Activity: sleep")) {
		t.Error("expected sleep at midnight")
	}
}
