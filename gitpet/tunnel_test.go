package main

import (
	"bytes"
	"slices"
	"testing"
	"time"
)

func TestTunnelUsesOnlyConnectedEmptyDays(t *testing.T) {
	// Two openings, a single way around the contributions and a
	// missing cell at the bottom of the last week.
	var c calendar
	rows := []string{".###.", "...#.", "##...", "####"}
	empty := map[stop]bool{}
	for col := 0; col < 5; col++ {
		for row, line := range rows {
			if col >= len(line) {
				continue
			}
			d := day{X: 402 + 16*col, Y: 90 + 16*row}
			if line[col] == '#' {
				d.Count, d.Shade = 1, 1
			} else {
				empty[stop{d.X + 6, d.Y + 6}] = true
			}
			c.Days = append(c.Days, d)
		}
	}
	path := c.tunnel()
	if len(path) != len(empty) || path[0].Y != 96 || path[len(path)-1].Y != 96 {
		t.Fatalf("wrong tunnel: %v", path)
	}
	for i, p := range path {
		if !empty[p] {
			t.Fatalf("used a missing, active or repeated date: %v", p)
		}
		delete(empty, p)
		if i > 0 {
			dx, dy := abs(p.X-path[i-1].X), abs(p.Y-path[i-1].Y)
			if dx+dy != 16 {
				t.Fatalf("skipped a cell at %v", p)
			}
		}
	}
	if !slices.Equal(path, c.tunnel()) {
		t.Fatal("same grid produced a different route")
	}
	v := view{Calendar: &c, Dive: path, Mode: "walk"}
	frames := v.Route()
	if frames[0].X != path[0].X || frames[2].X != path[len(path)-1].X || frames[0].X != frames[len(frames)-1].X {
		t.Fatalf("surface route detached from tunnel: %v", frames)
	}
	// A new contribution blocks the only passage. No route may cut
	// diagonally past it, use future dates, or cross a green day.
	c.Days[5].Count, c.Days[5].Shade = 2, 1
	if got := c.tunnel(); len(got) > 0 {
		t.Errorf("blocked path: %v", got)
	}
}

func TestCalendarTunnelFallback(t *testing.T) {
	c, err := parseCalendar(bytes.NewBufferString(publicYear()), "example")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		mode       string
		full, want bool
	}{
		{"walk", false, true}, {"sleep", false, false}, {"walk", true, false},
	} {
		if tc.full {
			for i := range c.Days {
				c.Days[i].Count, c.Days[i].Shade = 1, 1
			}
		}
		data, err := render(activity{Calendar: c}, tc.mode, "calendar", time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		checkSVG(t, data)
		if bytes.Contains(data, []byte(`class="burrow"`)) != tc.want {
			t.Fatalf("unexpected tunnel for %+v", tc)
		}
		if tc.full && !bytes.Contains(data, []byte(`class="pose-jump"`)) {
			t.Fatal("lost the fallback surface animation")
		}
	}
}
