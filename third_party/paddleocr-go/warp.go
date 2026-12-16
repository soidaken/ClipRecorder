package ocr

import "fmt"

// solveHomography computes the 8 coefficients (a..h) of the perspective
// transform mapping each src[i] to dst[i]:
//
//	X = (a*x + b*y + c) / (g*x + h*y + 1)
//	Y = (d*x + e*y + f) / (g*x + h*y + 1)
//
// via Gaussian elimination with partial pivoting on the resulting 8x8 linear
// system. Used by cropWarp with src/dst swapped from the "natural" direction
// (i.e. solved as dest-rectangle -> source-quad) so the result can be used
// directly for inverse sampling without a separate matrix inversion.
func solveHomography(src, dst [4]point) (a, b, c, d, e, f, g, h float64, err error) {
	// Build the 8x8 system A*coef = rhs, two rows per point correspondence.
	var A [8][8]float64
	var rhs [8]float64
	for i := 0; i < 4; i++ {
		x, y := src[i].X, src[i].Y
		X, Y := dst[i].X, dst[i].Y

		r := 2 * i
		A[r] = [8]float64{x, y, 1, 0, 0, 0, -x * X, -y * X}
		rhs[r] = X

		A[r+1] = [8]float64{0, 0, 0, x, y, 1, -x * Y, -y * Y}
		rhs[r+1] = Y
	}

	coef, err := solveLinear8(A, rhs)
	if err != nil {
		return 0, 0, 0, 0, 0, 0, 0, 0, err
	}
	return coef[0], coef[1], coef[2], coef[3], coef[4], coef[5], coef[6], coef[7], nil
}

// solveLinear8 solves an 8x8 linear system via Gaussian elimination with
// partial pivoting.
func solveLinear8(a [8][8]float64, b [8]float64) ([8]float64, error) {
	const n = 8
	// Augment: work on copies so callers' inputs are untouched.
	m := a
	rhs := b

	for col := 0; col < n; col++ {
		// Partial pivot.
		pivot := col
		best := abs(m[col][col])
		for r := col + 1; r < n; r++ {
			if v := abs(m[r][col]); v > best {
				best = v
				pivot = r
			}
		}
		if best < 1e-12 {
			return [8]float64{}, fmt.Errorf("ocr: singular homography system (degenerate box)")
		}
		if pivot != col {
			m[col], m[pivot] = m[pivot], m[col]
			rhs[col], rhs[pivot] = rhs[pivot], rhs[col]
		}

		for r := col + 1; r < n; r++ {
			factor := m[r][col] / m[col][col]
			if factor == 0 {
				continue
			}
			for c := col; c < n; c++ {
				m[r][c] -= factor * m[col][c]
			}
			rhs[r] -= factor * rhs[col]
		}
	}

	var x [8]float64
	for row := n - 1; row >= 0; row-- {
		sum := rhs[row]
		for c := row + 1; c < n; c++ {
			sum -= m[row][c] * x[c]
		}
		x[row] = sum / m[row][row]
	}
	return x, nil
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

// applyHomography evaluates the transform (a..h, see solveHomography) at (x,y).
func applyHomography(a, b, c, d, e, f, g, h, x, y float64) (X, Y float64) {
	denom := g*x + h*y + 1
	return (a*x + b*y + c) / denom, (d*x + e*y + f) / denom
}
