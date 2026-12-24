package main

import (
	"fmt"
	"strings"
)

type pose struct {
	Name, SVG, Keyframes string
	Initial              int
}

// Takeoff times as percentages of the scene loop.
func (v view) takeoffs() []int {
	if v.Calendar == nil {
		return []int{11, 18, 31, 38, 47, 54, 79, 86}
	}
	var times []int
	for _, leg := range v.legs() {
		times = append(times, leg.arrive-5)
	}
	return times
}

// The scene moves the cat between landings. The sprites supply the
// small movements within each pose, independently of travel speed.
func (v view) timeline() [100]string {
	var t [100]string
	if v.Mode == "sleep" {
		for i := range t {
			t[i] = "sleep"
		}
		return t
	}
	greeting := "sit"
	if v.Mode == "play" || v.Mode == "code" {
		greeting = v.Mode
	}
	for i := range t {
		switch {
		case i < 8 || i >= 93:
			t[i] = greeting
		case len(v.Dive) > 0 && i < 36:
			t[i] = "sit"
		case i >= 63 && i < 74:
			t[i] = "sleep"
		case i >= 74 && i < 76:
			t[i] = "stretch"
		case i >= 28 && i < 61:
			t[i] = "run"
		case i >= 8 && i < 25 || i >= 76 && i < 93:
			t[i] = "walk"
		default:
			t[i] = "sit"
		}
	}
	for _, start := range v.takeoffs() {
		// 200 ms to squeeze, 800 ms in the air and 200 ms to rebound.
		for i := start - 1; i < start+5; i++ {
			t[i] = "jump"
		}
	}
	return t
}

// Use the grounded drawings in jump.svg. The scene already supplies
// the platform-to-platform arc, so the sprite only changes shape here.
func (v view) Jumps() string {
	starts := v.takeoffs()
	var css strings.Builder
	for _, phase := range []struct {
		name string
		// Each interval specifies [start, end) in 50 ms ticks from takeoff.
		intervals [][2]int
	}{
		{"gather", [][2]int{{-4, -2}, {18, 19}}},
		{"squash", [][2]int{{-2, 0}}},
		{"spring", [][2]int{{0, 2}, {14, 16}}},
		{"ball", [][2]int{{2, 14}}},
		{"impact", [][2]int{{16, 17}}},
		{"splat", [][2]int{{17, 18}}},
		{"rebound", [][2]int{{19, 20}}},
	} {
		fmt.Fprintf(&css, ".pose-jump g[data-jump=%[1]s]{animation:hop-%[1]s 20s step-end infinite!important}\n", phase.name)
		fmt.Fprintf(&css, "@keyframes hop-%s{0%%,100%%{opacity:0}", phase.name)
		for _, start := range starts {
			for _, span := range phase.intervals {
				from := float64(start) + float64(span[0])/4
				to := float64(start) + float64(span[1])/4
				fmt.Fprintf(&css, "%g%%{opacity:1}%g%%{opacity:0}", from, to)
			}
		}
		css.WriteString("}\n")
	}
	return css.String()
}

// Both roll sprites have eleven drawings in the same order. Fit a full
// tumble to each stretch of ground so a new leg never starts upside down.
func (v view) Rolls() string {
	t := v.timeline()
	// Hold the squashed landing longer than the passing poses.
	beats := [...]int{0, 3, 6, 9, 12, 15, 19, 22, 24, 26, 29, 32}
	var css strings.Builder
	for frame := 0; frame < len(beats)-1; frame++ {
		fmt.Fprintf(&css, ".pose-walk g[shape-rendering]>g:nth-child(%[1]d),.pose-run g[shape-rendering]>g:nth-child(%[1]d){animation:tumble%[1]d 20s step-end infinite!important}\n", frame+1)
		fmt.Fprintf(&css, "@keyframes tumble%d{0%%,100%%{opacity:0}", frame+1)
		for i := 0; i < len(t); {
			if t[i] != "walk" && t[i] != "run" {
				i++
				continue
			}
			start := i
			for i < len(t) && t[i] == t[start] {
				i++
			}
			// On a one-beat offline ledge, hold the curled pose instead of
			// squeezing eleven frames into the 200 ms before the next hop.
			if i-start == 1 {
				if frame == 0 {
					fmt.Fprintf(&css, "%d%%{opacity:1}%d%%{opacity:0}", start, i)
				}
				continue
			}
			at := func(beat int) float64 {
				return float64(start) + float64((i-start)*beat)/32
			}
			fmt.Fprintf(&css, "%g%%{opacity:1}%g%%{opacity:0}", at(beats[frame]), at(beats[frame+1]))
		}
		css.WriteString("}\n")
	}
	return css.String()
}

// Inline each distinct SVG once, in first-appearance order. The first
// pose doubles as the static image for reduced-motion clients.
func (v view) Poses() ([]pose, error) {
	t := v.timeline()
	var poses []pose
	seen := make(map[string]bool)
	for _, name := range t {
		if seen[name] {
			continue
		}
		seen[name] = true
		data, err := art.ReadFile("design/poses/" + name + ".svg")
		if err != nil {
			return nil, err
		}
		p := pose{Name: name, SVG: string(data)}
		if name == t[0] {
			p.Initial = 1
		}
		var css strings.Builder
		for i, active := range t {
			if i > 0 && (t[i-1] == name) == (active == name) {
				continue
			}
			opacity := 0
			if active == name {
				opacity = 1
			}
			fmt.Fprintf(&css, "%d%%{opacity:%d}", i, opacity)
		}
		p.Keyframes = css.String()
		poses = append(poses, p)
	}
	return poses, nil
}
