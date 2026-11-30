package plug

import (
	"slices"
	"testing"
)

// steps is a Parted processor of three parts that notes what ran, in
// order.
type steps struct {
	ran []string
}

func (s *steps) Prepare(Setup)        {}
func (s *steps) Process(b *Block)     { RunParts(s, b) }
func (s *steps) Latency() int         { return 0 }
func (s *steps) Tail() int            { return 0 }
func (s *steps) Reset()               {}
func (s *steps) Parts() int           { return 3 }
func (s *steps) Begin(*Block)         { s.ran = append(s.ran, "begin") }
func (s *steps) Part(i int, _ *Block) { s.ran = append(s.ran, string(rune('0'+i))) }
func (s *steps) End(*Block)           { s.ran = append(s.ran, "end") }

// RunParts, as a Parted processor's Process, runs Begin, every part in order, then End.
func TestRunPartsRunsBeginThePartsInOrderThenEnd(t *testing.T) {
	t.Parallel()
	var s steps
	var p Processor = &s
	p.Process(&Block{Frames: 8})
	if want := []string{"begin", "0", "1", "2", "end"}; !slices.Equal(s.ran, want) {
		t.Errorf("ran %v, want %v", s.ran, want)
	}
}
