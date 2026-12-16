package ocr

import (
	"math"
	"sort"
)

// point is an internal float64 2D point, used for geometry precision
// throughout detection postprocessing. The public API (Line.Box) uses
// float32 Points; conversion happens at the package boundary.
type point struct{ X, Y float64 }

// convexHull returns the convex hull of pts in counter-clockwise order,
// via Andrew's monotone chain (O(n log n)). Duplicate points are tolerated.
// Returns fewer than 3 points if pts doesn't span an area (collinear or a
// single point) - callers must handle that degenerate case.
func convexHull(pts []point) []point {
	if len(pts) < 3 {
		return append([]point{}, pts...)
	}

	sorted := append([]point{}, pts...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].X != sorted[j].X {
			return sorted[i].X < sorted[j].X
		}
		return sorted[i].Y < sorted[j].Y
	})

	cross := func(o, a, b point) float64 {
		return (a.X-o.X)*(b.Y-o.Y) - (a.Y-o.Y)*(b.X-o.X)
	}

	n := len(sorted)
	hull := make([]point, 0, 2*n)

	// Lower hull.
	for _, p := range sorted {
		for len(hull) >= 2 && cross(hull[len(hull)-2], hull[len(hull)-1], p) <= 0 {
			hull = hull[:len(hull)-1]
		}
		hull = append(hull, p)
	}
	// Upper hull.
	lower := len(hull) + 1
	for i := n - 2; i >= 0; i-- {
		p := sorted[i]
		for len(hull) >= lower && cross(hull[len(hull)-2], hull[len(hull)-1], p) <= 0 {
			hull = hull[:len(hull)-1]
		}
		hull = append(hull, p)
	}
	// Last point of hull == first point of hull (closing the loop); drop it.
	return hull[:len(hull)-1]
}

// minAreaRect computes the minimum-area rectangle enclosing a convex polygon
// hull (as returned by convexHull), via rotating calipers: for each hull
// edge, project every hull point onto that edge's direction and its normal
// (an orthonormal basis), take the resulting axis-aligned bounding box in
// that rotated frame, and keep the smallest-area candidate. Returns the 4
// corners (unordered w.r.t. PaddleOCR's convention - see orderMiniBoxCorners)
// and the rectangle's (width, height).
func minAreaRect(hull []point) (corners [4]point, width, height float64) {
	if len(hull) == 1 {
		return [4]point{hull[0], hull[0], hull[0], hull[0]}, 0, 0
	}
	if len(hull) == 2 {
		// Degenerate: a line segment. Treat it as a zero-height rectangle.
		d := point{hull[1].X - hull[0].X, hull[1].Y - hull[0].Y}
		length := hypot(d.X, d.Y)
		return [4]point{hull[0], hull[1], hull[1], hull[0]}, length, 0
	}

	bestArea := -1.0
	n := len(hull)
	for i := 0; i < n; i++ {
		p1 := hull[i]
		p2 := hull[(i+1)%n]
		dx, dy := p2.X-p1.X, p2.Y-p1.Y
		length := hypot(dx, dy)
		if length == 0 {
			continue
		}
		dirX, dirY := dx/length, dy/length // unit edge direction
		normX, normY := -dirY, dirX        // unit normal (orthogonal)

		minD, maxD := hypotProj(hull[0], dirX, dirY), hypotProj(hull[0], dirX, dirY)
		minN, maxN := hypotProj(hull[0], normX, normY), hypotProj(hull[0], normX, normY)
		for _, p := range hull[1:] {
			d := hypotProj(p, dirX, dirY)
			nrm := hypotProj(p, normX, normY)
			if d < minD {
				minD = d
			}
			if d > maxD {
				maxD = d
			}
			if nrm < minN {
				minN = nrm
			}
			if nrm > maxN {
				maxN = nrm
			}
		}

		w := maxD - minD
		h := maxN - minN
		area := w * h
		if bestArea < 0 || area < bestArea {
			bestArea = area
			width, height = w, h
			// Reconstruct corners from the orthonormal (dir, norm) basis:
			// any point's xy = (proj onto dir)*dirVec + (proj onto norm)*normVec.
			mk := func(d, nrm float64) point {
				return point{d*dirX + nrm*normX, d*dirY + nrm*normY}
			}
			corners = [4]point{mk(minD, minN), mk(maxD, minN), mk(maxD, maxN), mk(minD, maxN)}
		}
	}
	return corners, width, height
}

func hypotProj(p point, ux, uy float64) float64 {
	return p.X*ux + p.Y*uy
}

func hypot(x, y float64) float64 {
	return math.Sqrt(x*x + y*y)
}
