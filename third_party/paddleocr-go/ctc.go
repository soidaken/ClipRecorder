package ocr

import "strings"

// CTCGreedyDecode decodes a [timesteps, numClasses] row-major probability (or
// raw logit - only relative ordering matters for argmax) matrix into text via
// greedy CTC decoding: per-timestep argmax, collapse consecutive repeats of
// the same class, drop blankIndex. charset must have exactly numClasses
// entries; charset[c] is the text emitted for class c (charset[blankIndex] is
// never used and may be empty) - callers own whatever index convention their
// specific model's dictionary file uses (e.g. index 0 reserved for blank vs.
// appended at the end differs across PaddleOCR releases, so this function
// does not assume one).
//
// Returns the decoded string and the mean of the per-kept-timestep max
// probability, as a rough per-line confidence signal.
func CTCGreedyDecode(probs []float32, timesteps, numClasses int, charset []string, blankIndex int) (string, float32) {
	if timesteps <= 0 || numClasses <= 0 || len(charset) != numClasses {
		return "", 0
	}

	var sb strings.Builder
	var confSum float32
	var confCount int
	prevIdx := -1

	for t := 0; t < timesteps; t++ {
		row := probs[t*numClasses : (t+1)*numClasses]
		best := 0
		bestVal := row[0]
		for c := 1; c < numClasses; c++ {
			if row[c] > bestVal {
				bestVal = row[c]
				best = c
			}
		}

		if best == prevIdx {
			continue // collapse consecutive duplicate class
		}
		prevIdx = best
		if best == blankIndex {
			continue
		}

		sb.WriteString(charset[best])
		confSum += bestVal
		confCount++
	}

	if confCount == 0 {
		return "", 0
	}
	return sb.String(), confSum / float32(confCount)
}
