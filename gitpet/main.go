// GitPet generates a standalone animated SVG for a GitHub profile.
package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"text/template"
	"time"
	_ "time/tzdata"
)

//go:embed art/*.tmpl design/poses/*.svg
var art embed.FS

var scene = template.Must(template.ParseFS(art, "art/*.tmpl"))
var login = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9-]{0,38}$`)

type activity struct {
	Commits  int
	Latest   time.Time
	Calendar *calendar
}

// Use the public index without credentials, even if the runner has a token.
func fetchActivity(client *http.Client, owner string) (activity, error) {
	if !login.MatchString(owner) {
		return activity{}, fmt.Errorf("invalid GitHub login %q", owner)
	}
	q := url.Values{"q": {"author:" + owner}, "sort": {"author-date"}, "order": {"desc"}, "per_page": {"1"}}
	req, err := http.NewRequest(http.MethodGet, "https://api.github.com/search/commits?"+q.Encode(), nil)
	if err != nil {
		return activity{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "GitPet")
	resp, err := client.Do(req)
	if err != nil {
		return activity{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return activity{}, fmt.Errorf("GitHub commit search: %s", resp.Status)
	}
	var result struct {
		Total      *int `json:"total_count"`
		Incomplete bool `json:"incomplete_results"`
		Items      []struct {
			Commit struct {
				Author struct{ Date time.Time }
			}
		}
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&result); err != nil {
		return activity{}, fmt.Errorf("decode GitHub response: %w", err)
	}
	if result.Incomplete || result.Total == nil || *result.Total < 0 {
		return activity{}, errors.New("incomplete GitHub search")
	}
	a := activity{Commits: *result.Total}
	if a.Commits > 0 {
		if len(result.Items) == 0 || result.Items[0].Commit.Author.Date.IsZero() {
			return activity{}, errors.New("missing latest commit date")
		}
		a.Latest = result.Items[0].Commit.Author.Date
	}
	return a, nil
}

func night(t time.Time) bool { return t.Hour() < 6 || t.Hour() >= 22 }

func (a activity) mood(now time.Time) string {
	// A calendar reports UTC dates, not commit timestamps. A contribution
	// earlier in the day is not evidence of a late-night commit.
	if a.Calendar != nil {
		if night(now) {
			return "sleep"
		}
		days := a.Calendar.Days
		for i := len(days) - 1; i >= 0; i-- {
			if days[i].Count == 0 {
				continue
			}
			switch len(days) - 1 - i {
			case 0:
				return "code"
			case 1, 2:
				return "walk"
			default:
				return "play"
			}
		}
		return "walk"
	}
	age := now.Sub(a.Latest)
	recent := !a.Latest.IsZero() && age >= 0 && age < 2*time.Hour
	if night(now) {
		if recent && night(a.Latest.In(now.Location())) {
			return "late"
		}
		return "sleep"
	}
	if recent {
		return "code"
	}
	if !a.Latest.IsZero() && age >= 72*time.Hour {
		return "play"
	}
	return "walk"
}

type view struct {
	Mode     string
	Level    int
	Progress int
	Calendar *calendar
	Dive     []stop
}

// Five landings on a 53-column grid. Digits choose shades, dots are empty.
// The blocks are decorative and do not represent the owner's calendar.
func (view) Tiles() []tile {
	rows := []string{
		".......... .......... 1232123431212 .......... ..........",
		".......... .......... 0.10.12101.0. .......... ..........",
		".......... 2321123412 ...0..10..... .......... ..........",
		".......... 010..021.0 ......0...... 1213242123 ..........",
		".......... .0....1... ............. 0.121..01. ..........",
		"1231214321 ......0... ............. ...0...... ..........",
		".0.01.110. .......... ............. .......... 2123134211",
	}
	var tiles []tile
	for y, row := range rows {
		x := 2
		for _, c := range row {
			if c == ' ' {
				continue
			}
			if c != '.' {
				tiles = append(tiles, tile{x, 90 + 16*y, int(c - '0')})
			}
			x += 16
		}
	}
	return tiles
}

type tile struct{ X, Y, Shade int }

func render(a activity, mode, theme string, now time.Time) ([]byte, error) {
	if a.Commits < 0 {
		return nil, errors.New("commits must be non-negative")
	}
	v := view{Mode: mode, Level: 1 + a.Commits/20, Progress: a.Commits % 20, Calendar: a.Calendar}
	switch mode {
	case "auto":
		v.Mode = a.mood(now)
	case "late", "sleep", "walk", "play", "code":
	default:
		return nil, fmt.Errorf("unknown mode %q", mode)
	}
	switch theme {
	case "calendar":
		if a.Calendar == nil {
			return nil, errors.New("calendar needs -user")
		}
		if v.Mode != "sleep" {
			v.Dive = a.Calendar.tunnel()
		}
	case "mini":
	default:
		return nil, fmt.Errorf("unknown theme %q", theme)
	}
	var b bytes.Buffer
	if err := scene.ExecuteTemplate(&b, "mini.tmpl", v); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func run(args []string, client *http.Client) error {
	flags := flag.NewFlagSet("gitpet", flag.ContinueOnError)
	owner := flags.String("user", "", "GitHub username for a public contribution calendar")
	mode := flags.String("mode", "", "walk, sleep, code, play, late, or auto (default: walk offline, auto with -user)")
	theme := flags.String("theme", "", "calendar (default with -user) or mini (offline default)")
	zone := flags.String("tz", "Asia/Shanghai", "IANA time zone for auto mode")
	count := flags.Int("commits", 0, "offline commit count")
	out := flags.String("out", "pet.svg", "output SVG filename")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	loc, err := time.LoadLocation(*zone)
	if err != nil {
		return err
	}
	a := activity{Commits: *count}
	if *theme == "" {
		*theme = "mini"
		if *owner != "" {
			*theme = "calendar"
		}
	}
	if *owner != "" {
		if *theme == "calendar" {
			a.Calendar, err = fetchCalendar(client, *owner)
		} else {
			a, err = fetchActivity(client, *owner)
		}
		if err != nil {
			return err
		}
		if *mode == "" {
			*mode = "auto"
		}
	}
	if *mode == "" {
		*mode = "walk"
	}
	data, err := render(a, *mode, *theme, time.Now().In(loc))
	if err != nil {
		return err
	}
	return os.WriteFile(*out, data, 0644)
}

func main() {
	err := run(os.Args[1:], &http.Client{Timeout: 20 * time.Second})
	if err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "gitpet:", err)
		os.Exit(1)
	}
}
