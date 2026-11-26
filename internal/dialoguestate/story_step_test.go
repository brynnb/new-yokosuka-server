package dialoguestate

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"testing"
)

func TestStoryStepOriginalTablePriority(t *testing.T) {
	snapshot := Snapshot{}
	if _, err := snapshot.StoryStep(); err == nil {
		t.Fatal("accepted a missing bank")
	}
	snapshot.State.Banks.Bank2 = make([]byte, StoryBank2ByteLength)
	for _, row := range []struct{ bit, step int }{{-1, 0}, {40, 21}, {90, 33}, {100, 41}, {852, 41}, {130, 53}, {140, 61}, {979, 979}} {
		if row.bit >= 0 {
			snapshot.State.Banks.Bank2[row.bit/8] |= 1 << uint(row.bit%8)
		}
		if s, err := snapshot.StoryStep(); err != nil || s != row.step {
			t.Fatalf("added bit %d: STEP=%d, err=%v; want %d", row.bit, s, err, row.step)
		}
	}
}

func TestStoryStepTableMatchesOriginal(t *testing.T) {
	data := make([]byte, (len(storySteps)+1)*4)
	for i, row := range storySteps {
		binary.LittleEndian.PutUint16(data[i*4:], uint16(row.step))
		binary.LittleEndian.PutUint16(data[i*4+2:], uint16(row.bit))
	}
	if got := fmt.Sprintf("%x", sha256.Sum256(data)); got != "d26687953dc8a6090d84b43907ba3d69c83681baea4340a1aed98f9a2ba15937" {
		t.Fatalf("changed native STEP priority table: %s", got)
	}
}
