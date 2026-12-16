package recording

// QPC anchors the stream to video once. Device frame positions then preserve
// each sample exactly, without independently rounding every packet's QPC.
type packetClock struct {
	anchored     bool
	position     uint64
	lastPosition uint64
	start, next  int64
}

func (c *packetClock) place(position uint64, observed int64, frames uint32, valid bool) int64 {
	start := c.next
	if valid {
		wasAnchored := c.anchored
		if !c.anchored || position < c.lastPosition {
			c.position, c.start, c.anchored = position, observed, true
		}
		start = c.start + int64(position-c.position)
		if wasAnchored && start-c.next <= 96 && c.next-start <= 96 && observed-c.next <= 96 && c.next-observed <= 96 {
			start = c.next
		}
		// Some output devices report positions in their native sample-rate
		// units even though WASAPI converts captured frames to 48 kHz. Use the
		// QPC timeline when those clocks disagree, without introducing packet
		// gaps for ordinary timestamp rounding jitter.
		if start-observed > 96 || observed-start > 96 {
			start = observed
			if observed-c.next <= 96 && c.next-observed <= 96 {
				start = c.next
			}
			c.position, c.start = position, start
		}
		c.lastPosition = position
	} else if !c.anchored && c.next == 0 {
		start = observed
	}
	c.next = start + int64(frames)
	return start
}
