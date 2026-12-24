package main

import (
	"fmt"
	"slices"
	"strings"
)

// The top row is the rim. Enter through one empty Sunday and come
// back through another. Only dates present in the calendar are usable.
func (c calendar) tunnel() []stop {
	empty := make(map[stop]bool)
	var holes []stop
	for _, d := range c.Days {
		if d.Count != 0 || d.Shade != 0 {
			continue
		}
		p := stop{d.X + 6, d.Y + 6}
		empty[p] = true
		if p.Y == 96 && p.X >= 48 && p.X <= 800 {
			holes = append(holes, p)
		}
	}

	// Search below the rim from each opening. Downward steps come
	// first so equally short paths dip into the calendar.
	parents := make([]map[stop]stop, len(holes))
	for i, start := range holes {
		prev := map[stop]stop{start: start}
		queue := []stop{start}
		for j := 0; j < len(queue); j++ {
			p := queue[j]
			for _, step := range []stop{{0, 16}, {16, 0}, {-16, 0}, {0, -16}} {
				next := stop{p.X + step.X, p.Y + step.Y}
				if _, seen := prev[next]; !seen && next.Y > 96 && empty[next] {
					prev[next] = p
					queue = append(queue, next)
				}
			}
		}
		parents[i] = prev
	}

	// Join two shortest paths at a low point. Keep the trip short
	// enough to see the cat bend around corners at README scale.
	var best []stop
	bestScore := -1 << 30
	for i, a := range holes {
		for j := i + 1; j < len(holes); j++ {
			b := holes[j]
			if b.X-a.X > 16*20 {
				break
			}
			for _, d := range c.Days {
				mid := stop{d.X + 6, d.Y + 6}
				if mid.Y <= 96 || mid.X < a.X || mid.X > b.X {
					continue
				}
				left, right := parents[i], parents[j]
				if _, ok := left[mid]; !ok {
					continue
				}
				if _, ok := right[mid]; !ok || left[mid] == right[mid] {
					continue
				}
				var path []stop
				for p := mid; p != a; p = left[p] {
					path = append(path, p)
				}
				path = append(path, a)
				slices.Reverse(path)
				for p := mid; p != b; p = right[p] {
					path = append(path, right[p])
				}
				if len(path) < 5 || len(path) > 26 {
					continue
				}
				turns := 0
				for k := 2; k < len(path); k++ {
					if path[k-2].X != path[k].X && path[k-2].Y != path[k].Y {
						turns++
					}
				}
				score := mid.Y + min(8, turns)*16 - abs(len(path)-22)*12 - abs(a.X-408)/3 - abs(b.X-632)/3
				if score > bestScore && simple(path) {
					best, bestScore = path, score
				}
			}
		}
	}
	return best
}

func abs(n int) int { return max(n, -n) }

func simple(path []stop) bool {
	for i, p := range path {
		if slices.Contains(path[:i], p) {
			return false
		}
	}
	return true
}

// A turn takes an extra half beat: the head waits just long enough
// for the body to bunch up before changing direction.
func (v view) Flow(eyes bool) string {
	path := v.Dive
	if len(path) < 2 {
		return ""
	}
	beats := 2 * (len(path) - 1)
	turn := func(i int) bool {
		return i > 0 && i < len(path)-1 && path[i-1].X != path[i+1].X && path[i-1].Y != path[i+1].Y
	}
	for i := range path {
		if turn(i) {
			beats++
		}
	}
	var css strings.Builder
	n := 0
	for i, p := range path {
		if i == 0 {
			css.WriteString("0%,")
		}
		at := func() float64 { return 9 + 21*float64(n)/float64(beats) }
		fmt.Fprintf(&css, "%.3f%%", at())
		if turn(i) {
			n++
			fmt.Fprintf(&css, ",%.3f%%", at())
		}
		if i == len(path)-1 {
			css.WriteString(",100%")
		}
		if eyes {
			// Look toward the next tile as soon as we reach a corner.
			if next := i + 1; i > 0 && next < len(path) {
				p = stop{(path[next].X - p.X) / 16, (path[next].Y - p.Y) / 16}
			} else {
				p = stop{}
			}
		}
		fmt.Fprintf(&css, "{transform:translate(%dpx,%dpx)", p.X, p.Y)
		// Ease into a bend and away from it, without slowing down on
		// every single tile of a straight section.
		if !eyes && i+1 < len(path) {
			start, end := i == 0 || turn(i), i+2 == len(path) || turn(i+1)
			switch {
			case start && end:
				css.WriteString(";animation-timing-function:cubic-bezier(.33,.1,.67,.9)")
			case start:
				css.WriteString(";animation-timing-function:cubic-bezier(.33,.1,.67,.67)")
			case end:
				css.WriteString(";animation-timing-function:cubic-bezier(.33,.33,.67,.9)")
			}
		}
		css.WriteString("}\n")
		n += 2
	}
	return css.String()
}
