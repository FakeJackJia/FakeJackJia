package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Mimic the weekday-major order, including a partially filled final week.
func publicYear() string {
	start := time.Date(2025, 12, 21, 0, 0, 0, 0, time.UTC)
	var b strings.Builder
	b.WriteString(`<div data-from="2025-12-21 00:00:00 UTC" data-to="2026-12-24 23:59:59 UTC"><table>`)
	for row := 0; row < 7; row++ {
		b.WriteString("<tr>")
		for i := row; i < 369; i += 7 {
			level, n := 0, "No contributions"
			switch i {
			case 41*7 + 4:
				level, n = 1, "1 contribution"
			case 47*7 + 4:
				level, n = 4, "6 contributions"
			}
			fmt.Fprintf(&b, `<td id="day-%d" data-level="%d" data-date="%s"></td><tool-tip for="day-%d">%s on Thursday</tool-tip>`, i, level, start.AddDate(0, 0, i).Format(time.DateOnly), i, n)
		}
		b.WriteString("</tr>")
	}
	b.WriteString("</table></div>")
	return b.String()
}

func TestPublicCalendar(t *testing.T) {
	c, err := parseCalendar(strings.NewReader(publicYear()), "example")
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Days) != 369 || c.Total != 7 || len(c.Months) != 12 {
		t.Fatalf("days=%d total=%d months=%d", len(c.Days), c.Total, len(c.Months))
	}
	if got := c.Days[47*7+4]; got != (day{Date: "2026-11-19", Shade: 4, Count: 6, X: 754, Y: 154}) {
		t.Fatalf("incorrect cell: %+v", got)
	}
	if c.Stops()[4] != (stop{760, 154}) {
		t.Error("peak day should be a landing")
	}
	path := view{Calendar: c}.Route()
	for _, leg := range calendarLegs {
		var plant, takeoff, top, landing frame
		for _, p := range path {
			switch p.At {
			case leg.arrive - 6:
				plant = p
			case leg.arrive - 5:
				takeoff = p
			case leg.arrive - 3:
				top = p
			case leg.arrive - 1:
				landing = p
			}
		}
		if plant.X != takeoff.X || plant.Y != takeoff.Y || top.Y >= min(takeoff.Y, landing.Y) {
			t.Fatalf("bad takeoff or arc: %+v", leg)
		}
	}
	for i, p := range path {
		if p.X < 38 || p.X > 810 || p.Y < 51 || p.Y > 186 || i > 0 && p.At <= path[i-1].At {
			t.Errorf("invalid frame: %+v", p)
		}
	}
	a := activity{Calendar: c}
	noon := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	if a.mood(noon) != "play" || a.mood(noon.Add(12*time.Hour)) != "sleep" {
		t.Fatal("unexpected calendar mood")
	}
	for _, mode := range []string{"auto", "sleep", "walk", "code", "late", "play"} {
		data, err := render(a, mode, "calendar", noon)
		if err != nil {
			t.Fatal(err)
		}
		checkSVG(t, data)
		if bytes.Count(data, []byte("data-date=")) != 369 || !bytes.Contains(data, []byte("7 contributions in the last year")) {
			t.Errorf("missing calendar in %s", mode)
		}
	}
}

func TestCalendarSync(t *testing.T) {
	body := publicYear()
	client := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "https://github.com/users/example/contributions" || r.Header.Get("Authorization") != "" {
			t.Fatalf("unexpected request %v", r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	file := filepath.Join(t.TempDir(), "pet.svg")
	args := []string{"-user", "example", "-mode", "walk", "-out", file}
	if err := run(args, client); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := run(args, client); err != nil {
		t.Fatal(err)
	}
	body = strings.Replace(body, "2026-11-19", "2026-11-18", 1)
	if err := run(args, client); err == nil {
		t.Error("accepted duplicate and missing dates")
	}
	body = "<html>No calendar available</html>"
	if err := run(args, client); err == nil {
		t.Error("accepted missing calendar")
	}
	after, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(before, after) {
		t.Error("refresh overwrote last valid image")
	}
}
