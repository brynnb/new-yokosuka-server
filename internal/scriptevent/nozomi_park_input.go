package scriptevent

import "github.com/brynnb/new-yokosuka-server/internal/scriptruntime"

// parkAllyInputMatches replays JD00 child 0x75d54 once per approach-film tick.
// Clients send held-mask changes, so repeated letters require a sampled release.
func parkAllyInputMatches(samples []scriptruntime.ParkInputSample, frameCount int) bool {
	if (frameCount != 220 && frameCount != 230) || len(samples) > frameCount {
		return false
	}
	previousFrame := -1
	var previousMask uint16
	for _, sample := range samples {
		if sample.Frame <= previousFrame || sample.Frame < 0 || sample.Frame >= frameCount || sample.Mask == previousMask {
			return false
		}
		previousFrame, previousMask = sample.Frame, sample.Mask
	}

	sequence := [...]int{2, 2, 512, 4, 1024, 1024, 1024}
	position, lastAccepted, ticks, next := 0, 0, 0, 0
	held := 0
	released, matched := false, false
	for frame := 0; frame < frameCount; frame++ {
		if next < len(samples) && samples[next].Frame == frame {
			held = int(samples[next].Mask)
			next++
		}
		if held == 0 {
			released = true
		}
		if held != 0 && held != lastAccepted {
			released = false
			if matched {
				// The original exits to its inactive loop when a disjoint new
				// button is pressed after the code has already been accepted.
				if held&lastAccepted == 0 {
					return false
				}
			} else if held == sequence[position] {
				lastAccepted, ticks = held, 0
				position++
				matched = position == len(sequence)
			} else if held&lastAccepted == 0 {
				position, lastAccepted, ticks = 0, -1, 0
			}
		} else if !matched && released && position > 0 && held == sequence[position] && held == sequence[position-1] {
			lastAccepted, ticks, released = held, 0, false
			position++
			matched = position == len(sequence)
		}
		ticks++
		if ticks > 5 && !matched {
			position, lastAccepted, ticks = 0, -1, 0
		}
	}
	return matched
}
