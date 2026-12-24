package main

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Read the same public calendar a signed-out visitor sees. No personal token,
// cookies or private repository access are needed.
func fetchCalendar(client *http.Client, owner string) (*calendar, error) {
	if !login.MatchString(owner) {
		return nil, fmt.Errorf("invalid GitHub login %q", owner)
	}
	req, err := http.NewRequest(http.MethodGet, "https://github.com/users/"+owner+"/contributions", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept-Language", "en-US")
	req.Header.Set("User-Agent", "GitPet")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub calendar: %s", resp.Status)
	}
	return parseCalendar(io.LimitReader(resp.Body, 4<<20), owner)
}

type calendar struct {
	Owner  string
	Days   []day
	Total  int
	Months []month
}
type day struct {
	Date         string
	Shade, Count int
	X, Y         int
}
type month struct {
	X    int
	Name string
}

func attribute(tag xml.StartElement, name string) string {
	for _, attr := range tag.Attr {
		if attr.Name.Local == name {
			return attr.Value
		}
	}
	return ""
}

// The table is in weekday order. Match each tooltip by ID, then sort by
// date. Reject partial or inconsistent pages before overwriting the SVG.
func parseCalendar(r io.Reader, owner string) (*calendar, error) {
	d := xml.NewDecoder(r)
	d.Strict = false
	d.AutoClose = xml.HTMLAutoClose
	d.Entity = xml.HTMLEntity
	c := &calendar{Owner: owner}
	byID := map[string]int{}
	var first, last string
	for {
		token, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		tag, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		switch tag.Name.Local {
		case "div":
			if attribute(tag, "data-from") != "" && attribute(tag, "data-to") != "" {
				first, _, _ = strings.Cut(attribute(tag, "data-from"), " ")
				last, _, _ = strings.Cut(attribute(tag, "data-to"), " ")
			}
		case "td":
			date := attribute(tag, "data-date")
			if date == "" {
				continue
			}
			shade, err := strconv.Atoi(attribute(tag, "data-level"))
			if err != nil || shade < 0 || shade > 4 {
				return nil, fmt.Errorf("bad contribution level for %s", date)
			}
			byID[attribute(tag, "id")] = len(c.Days)
			c.Days = append(c.Days, day{Date: date, Shade: shade, Count: -1})
		case "tool-tip":
			i, ok := byID[attribute(tag, "for")]
			if !ok {
				continue
			}
			var label string
			if err := d.DecodeElement(&label, &tag); err != nil {
				return nil, err
			}
			prefix, _, ok := strings.Cut(strings.TrimSpace(label), " contribution")
			if !ok {
				return nil, errors.New("unexpected contribution tooltip")
			}
			if prefix == "No" {
				prefix = "0"
			}
			n, err := strconv.Atoi(strings.ReplaceAll(prefix, ",", ""))
			if err != nil || n < 0 || (n == 0) != (c.Days[i].Shade == 0) {
				return nil, fmt.Errorf("bad count for %s", c.Days[i].Date)
			}
			c.Days[i].Count = n
			c.Total += n
		}
	}
	start, err := time.Parse(time.DateOnly, first)
	if err != nil || start.Weekday() != time.Sunday || len(c.Days) < 365 || len(c.Days) > 371 {
		return nil, fmt.Errorf("unexpected contribution calendar: %d days from %q", len(c.Days), first)
	}
	sort.Slice(c.Days, func(i, j int) bool { return c.Days[i].Date < c.Days[j].Date })
	for i := range c.Days {
		day := &c.Days[i]
		date := start.AddDate(0, 0, i)
		if day.Count < 0 || date.Format(time.DateOnly) != day.Date {
			return nil, fmt.Errorf("incomplete calendar at %s", day.Date)
		}
		day.X, day.Y = 2+i/7*16, 90+i%7*16
		if date.Day() <= 7 && date.Weekday() == time.Sunday && day.X < 816 {
			c.Months = append(c.Months, month{day.X, date.Format("Jan")})
		}
	}
	if c.Days[len(c.Days)-1].Date != last {
		return nil, errors.New("incomplete final week")
	}
	return c, nil
}

// Pick one landing per section. Prefer its busiest day, keeping enough
// space for the whole cat at the edges. Empty sections still have a route.
type stop struct{ X, Y int }

func (c calendar) Stops() []stop {
	spots := []stop{{48, 170}, {216, 122}, {424, 90}, {616, 138}, {800, 186}}
	var best [5]int
	for _, d := range c.Days {
		section := min((d.X+6)*5/848, 4)
		if d.Count > best[section] {
			best[section] = d.Count
			spots[section] = stop{max(48, min(800, d.X+6)), d.Y}
		}
	}
	return spots
}

type frame struct {
	At, X, Y int
	Curve    string
}

// Times are percentages of the 20-second loop. Each arc ends one
// beat before arrival, leaving time for the cat to settle on its paws.
var calendarLegs = []struct{ depart, arrive, to int }{
	{8, 17, 3}, {17, 25, 4}, {28, 36, 3}, {36, 44, 2},
	{44, 53, 1}, {53, 61, 0}, {76, 84, 1}, {84, 93, 2},
}

func (v view) legs() []struct{ depart, arrive, to int } {
	if len(v.Dive) > 0 {
		// The underground trip replaces the first three surface hops.
		return calendarLegs[3:]
	}
	return calendarLegs
}

func (v view) Route() []frame {
	spots := v.Calendar.Stops()
	if len(v.Dive) > 0 {
		spots[2] = stop{v.Dive[0].X, 90}
		spots[3] = stop{v.Dive[len(v.Dive)-1].X, 90}
	}
	start := spots[2]
	frames := []frame{{0, start.X, start.Y, "linear"}}
	from := start
	if len(v.Dive) > 0 {
		frames = append(frames, frame{5, start.X, start.Y, "linear"})
		from = spots[3]
	}
	for _, leg := range v.legs() {
		to := spots[leg.to]
		// Stay planted while compressing and again on impact.
		frames = append(frames,
			frame{leg.depart, from.X, from.Y, "linear"},
			frame{leg.arrive - 6, (from.X + to.X) / 2, from.Y, "linear"},
			frame{leg.arrive - 5, (from.X + to.X) / 2, from.Y, "cubic-bezier(.33,.67,.67,1)"},
			frame{leg.arrive - 3, (from.X + 3*to.X) / 4, min(from.Y, to.Y) - 32, "cubic-bezier(.33,0,.67,.33)"},
			frame{leg.arrive - 1, to.X, to.Y, "linear"})
		from = to
	}
	return append(frames, frame{100, start.X, start.Y, "linear"})
}
