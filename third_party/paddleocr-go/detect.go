package ocr

import (
	"math"
	"sort"
)

// DBOptions configures the DB (Differentiable Binarization) detection
// postprocess. Defaults match PaddleOCR's documented DBPostProcess defaults;
// as with preprocessing options, these must still be verified against the
// actual pinned PP-OCRv5 export.
type DBOptions struct {
	Thresh      float64 // binarization threshold on the raw probability map
	BoxThresh   float64 // minimum mean probability inside a candidate box to keep it
	UnclipRatio float64 // box expansion factor
	MinSize     float64 // minimum shorter-side length (in resized-image pixels) to keep a box
}

// DefaultDBOptions returns PaddleOCR's documented DBPostProcess defaults.
func DefaultDBOptions() DBOptions {
	return DBOptions{Thresh: 0.3, BoxThresh: 0.6, UnclipRatio: 1.5, MinSize: 3}
}

// Box is a detected text region, in original-image pixel coordinates,
// ordered [top-left, top-right, bottom-right, bottom-left] per PaddleOCR's
// convention (see orderMiniBoxCorners).
type Box struct {
	Corners [4]Point
}

// Point is a 2D coordinate in original-image pixel space.
type Point struct{ X, Y float32 }

// DetectBoxes runs DB postprocessing on a detection model's raw output
// probability map (probMap, row-major, mapH x mapW - the resized/padded
// space the model actually ran on) and returns text-region boxes rescaled to
// the original image's pixel coordinates (origW x origH), sorted in reading
// order. ratioH/ratioW are (mapH/origH, mapW/origW), as returned by
// PreprocessDetection.
func DetectBoxes(probMap []float32, mapH, mapW int, ratioH, ratioW float64, origW, origH int, opts DBOptions) []Box {
	if len(probMap) != mapH*mapW {
		panic("ocr: DetectBoxes: probMap length does not match mapH*mapW")
	}

	mask := make([]bool, len(probMap))
	for i, p := range probMap {
		mask[i] = float64(p) > opts.Thresh
	}

	components := connectedComponents(mask, mapW, mapH)

	var boxes []Box
	for _, comp := range components {
		pts := make([]point, len(comp))
		for i, idx := range comp {
			pts[i] = point{X: float64(idx % mapW), Y: float64(idx / mapW)}
		}

		hull := convexHull(pts)
		if len(hull) < 3 {
			continue // no area, can't be a text box
		}

		corners, w, h := minAreaRect(hull)
		miniCorners := orderMiniBoxCorners(corners)
		shortSide := math.Min(w, h)
		if shortSide < opts.MinSize {
			continue
		}

		score := boxScoreFast(probMap, mapW, mapH, miniCorners)
		if score < opts.BoxThresh {
			continue
		}

		distance := unclipDistance(miniCorners, opts.UnclipRatio)
		expanded := unclipRect(miniCorners, distance)
		// Re-run get_mini_boxes on the expanded rectangle, mirroring
		// PaddleOCR: unclipping a rectangle by translating its edges outward
		// keeps it a rectangle, but re-deriving corner order from scratch
		// (rather than assuming unclipRect preserves index correspondence)
		// matches the reference implementation exactly and stays correct
		// even if unclipRect's corner order convention ever changes.
		reHull := convexHull(expanded[:])
		if len(reHull) < 3 {
			continue
		}
		reCorners, reW, reH := minAreaRect(reHull)
		finalCorners := orderMiniBoxCorners(reCorners)
		if math.Min(reW, reH) < opts.MinSize {
			continue
		}

		boxes = append(boxes, Box{Corners: rescaleCorners(finalCorners, ratioH, ratioW, origW, origH)})
	}

	return sortBoxesReadingOrder(boxes)
}

// connectedComponents labels 8-connected foreground regions in mask (w x h,
// row-major) via BFS flood fill. Returns each component as a list of pixel
// indices (y*w+x).
func connectedComponents(mask []bool, w, h int) [][]int {
	visited := make([]bool, len(mask))
	var components [][]int

	neighborsDX := [8]int{-1, 0, 1, -1, 1, -1, 0, 1}
	neighborsDY := [8]int{-1, -1, -1, 0, 0, 1, 1, 1}

	for start := 0; start < len(mask); start++ {
		if !mask[start] || visited[start] {
			continue
		}
		visited[start] = true
		queue := []int{start}
		comp := []int{start}
		for len(queue) > 0 {
			idx := queue[len(queue)-1]
			queue = queue[:len(queue)-1]
			x, y := idx%w, idx/w
			for k := 0; k < 8; k++ {
				nx, ny := x+neighborsDX[k], y+neighborsDY[k]
				if nx < 0 || nx >= w || ny < 0 || ny >= h {
					continue
				}
				nIdx := ny*w + nx
				if mask[nIdx] && !visited[nIdx] {
					visited[nIdx] = true
					queue = append(queue, nIdx)
					comp = append(comp, nIdx)
				}
			}
		}
		components = append(components, comp)
	}
	return components
}

// orderMiniBoxCorners reorders 4 arbitrary rectangle corners into PaddleOCR's
// get_mini_boxes convention: sort by X ascending, then pick the top/bottom of
// each X-pair by Y, producing [top-left, top-right, bottom-right, bottom-left]
// for a roughly axis-aligned rectangle (and a consistent, well-defined order
// for any rotation, matching the reference implementation exactly).
func orderMiniBoxCorners(c [4]point) [4]point {
	pts := c[:]
	sorted := append([]point{}, pts...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].X < sorted[j].X })

	var idx1, idx2, idx3, idx4 int
	if sorted[1].Y > sorted[0].Y {
		idx1, idx4 = 0, 1
	} else {
		idx1, idx4 = 1, 0
	}
	if sorted[3].Y > sorted[2].Y {
		idx2, idx3 = 2, 3
	} else {
		idx2, idx3 = 3, 2
	}
	return [4]point{sorted[idx1], sorted[idx2], sorted[idx3], sorted[idx4]}
}

// boxScoreFast computes the mean of the raw probability map inside the
// polygon defined by corners, matching PaddleOCR's box_score_fast: rasterize
// the polygon via horizontal scanline fill within its bounding rect, average
// probMap over the filled pixels.
func boxScoreFast(probMap []float32, mapW, mapH int, corners [4]point) float64 {
	xmin, xmax := corners[0].X, corners[0].X
	ymin, ymax := corners[0].Y, corners[0].Y
	for _, c := range corners[1:] {
		xmin, xmax = math.Min(xmin, c.X), math.Max(xmax, c.X)
		ymin, ymax = math.Min(ymin, c.Y), math.Max(ymax, c.Y)
	}
	x0 := clampInt(int(math.Floor(xmin)), 0, mapW-1)
	x1 := clampInt(int(math.Ceil(xmax)), 0, mapW-1)
	y0 := clampInt(int(math.Floor(ymin)), 0, mapH-1)
	y1 := clampInt(int(math.Ceil(ymax)), 0, mapH-1)
	if x1 < x0 || y1 < y0 {
		return 0
	}

	var sum float64
	var count int
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			if pointInPolygon(point{X: float64(x) + 0.5, Y: float64(y) + 0.5}, corners[:]) {
				sum += float64(probMap[y*mapW+x])
				count++
			}
		}
	}
	if count == 0 {
		return 0
	}
	return sum / float64(count)
}

// pointInPolygon is the standard ray-casting test.
func pointInPolygon(p point, poly []point) bool {
	inside := false
	n := len(poly)
	for i, j := 0, n-1; i < n; j, i = i, i+1 {
		pi, pj := poly[i], poly[j]
		if (pi.Y > p.Y) != (pj.Y > p.Y) &&
			p.X < (pj.X-pi.X)*(p.Y-pi.Y)/(pj.Y-pi.Y)+pi.X {
			inside = !inside
		}
	}
	return inside
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// unclipDistance is PaddleOCR's box expansion distance: polygon area times
// unclip ratio, divided by perimeter.
func unclipDistance(c [4]point, unclipRatio float64) float64 {
	area := polygonArea(c[:])
	perimeter := polygonPerimeter(c[:])
	if perimeter == 0 {
		return 0
	}
	return area * unclipRatio / perimeter
}

func polygonArea(pts []point) float64 {
	var a float64
	n := len(pts)
	for i := 0; i < n; i++ {
		j := (i + 1) % n
		a += pts[i].X*pts[j].Y - pts[j].X*pts[i].Y
	}
	return math.Abs(a) / 2
}

func polygonPerimeter(pts []point) float64 {
	var p float64
	n := len(pts)
	for i := 0; i < n; i++ {
		j := (i + 1) % n
		p += hypot(pts[j].X-pts[i].X, pts[j].Y-pts[i].Y)
	}
	return p
}

// unclipRect expands a rectangle (corners in get_mini_boxes order: TL, TR,
// BR, BL) outward by distance on every side. For a rectangle this is exact,
// not an approximation of pyclipper's general polygon-offset: pushing every
// edge of a rectangle outward by d is equivalent to growing each half-
// dimension by d, since opposite edges are parallel and offsetting them
// independently can't produce a different result than growing the rectangle
// uniformly from its center along its own two axes.
func unclipRect(c [4]point, distance float64) [4]point {
	center := point{
		X: (c[0].X + c[1].X + c[2].X + c[3].X) / 4,
		Y: (c[0].Y + c[1].Y + c[2].Y + c[3].Y) / 4,
	}
	// c[0]->c[1] is the "width" edge, c[0]->c[3] is the "height" edge.
	wx, wy := c[1].X-c[0].X, c[1].Y-c[0].Y
	hx, hy := c[3].X-c[0].X, c[3].Y-c[0].Y
	wLen := hypot(wx, wy)
	hLen := hypot(hx, hy)

	var dirW, dirH point
	if wLen > 0 {
		dirW = point{wx / wLen, wy / wLen}
	}
	if hLen > 0 {
		dirH = point{hx / hLen, hy / hLen}
	}

	newHalfW := wLen/2 + distance
	newHalfH := hLen/2 + distance

	mk := func(sw, sh float64) point {
		return point{
			X: center.X + sw*newHalfW*dirW.X + sh*newHalfH*dirH.X,
			Y: center.Y + sw*newHalfW*dirW.Y + sh*newHalfH*dirH.Y,
		}
	}
	return [4]point{mk(-1, -1), mk(1, -1), mk(1, 1), mk(-1, 1)}
}

// rescaleCorners maps corners from the resized/padded model-input space back
// to original image pixel coordinates, clamped to the image bounds - mirrors
// PaddleOCR's final box[:,0]/box[:,1] rescale-and-clip step.
func rescaleCorners(c [4]point, ratioH, ratioW float64, origW, origH int) [4]Point {
	var out [4]Point
	for i, p := range c {
		x := clampFloat(math.Round(p.X/ratioW), 0, float64(origW))
		y := clampFloat(math.Round(p.Y/ratioH), 0, float64(origH))
		out[i] = Point{X: float32(x), Y: float32(y)}
	}
	return out
}

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// sortBoxesReadingOrder mirrors PaddleOCR's sorted_boxes: primary sort by the
// top-left corner's Y then X, followed by a bubble pass that reorders boxes
// on (nearly) the same row by X - two boxes are treated as the same row when
// their top-left Y values differ by less than 10px in resized-image space.
func sortBoxesReadingOrder(boxes []Box) []Box {
	sorted := append([]Box{}, boxes...)
	sort.SliceStable(sorted, func(i, j int) bool {
		pi, pj := sorted[i].Corners[0], sorted[j].Corners[0]
		if pi.Y != pj.Y {
			return pi.Y < pj.Y
		}
		return pi.X < pj.X
	})

	for i := 0; i < len(sorted)-1; i++ {
		for j := i; j >= 0; j-- {
			a, b := sorted[j].Corners[0], sorted[j+1].Corners[0]
			if math.Abs(float64(b.Y-a.Y)) < 10 && b.X < a.X {
				sorted[j], sorted[j+1] = sorted[j+1], sorted[j]
			} else {
				break
			}
		}
	}
	return sorted
}
