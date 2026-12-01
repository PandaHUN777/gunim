package midi

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

// parts records what sendParts sends.
type parts struct {
	got [][]byte
}

func (p *parts) send(_ context.Context, b []byte) error {
	p.got = append(p.got, slices.Clone(b))
	return nil
}

func TestSendPartsSplitsAndTellsProgress(t *testing.T) {
	b := Sysex(make([]byte, 248)).AppendTo(nil) // 250 bytes
	var p parts
	var progress [][2]int
	err := sendParts(context.Background(), b, SysexOptions{Part: 100, Progress: func(sent, total int) {
		progress = append(progress, [2]int{sent, total})
	}}, p.send)
	if err != nil {
		t.Fatal(err)
	}
	sizes := make([]int, 0, len(p.got))
	for _, part := range p.got {
		sizes = append(sizes, len(part))
	}
	if !slices.Equal(sizes, []int{100, 100, 50}) {
		t.Errorf("parts of %v bytes, want 100, 100, 50", sizes)
	}
	if !bytes.Equal(bytes.Join(p.got, nil), b) {
		t.Error("the parts joined differ from the message")
	}
	if want := [][2]int{{100, 250}, {200, 250}, {250, 250}}; !slices.Equal(progress, want) {
		t.Errorf("progress %v, want %v", progress, want)
	}
}

func TestSendPartsPausesBetweenParts(t *testing.T) {
	var gaps []time.Duration
	defer func(f func(context.Context, time.Duration) error) { gapWait = f }(gapWait)
	gapWait = func(_ context.Context, d time.Duration) error {
		gaps = append(gaps, d)
		return nil
	}
	var p parts
	opt := SysexOptions{Part: 4, Gap: 5 * time.Millisecond, Progress: func(int, int) {}}
	if err := sendParts(context.Background(), make([]byte, 10), opt, p.send); err != nil {
		t.Fatal(err)
	}
	if len(p.got) != 3 || !slices.Equal(gaps, []time.Duration{opt.Gap, opt.Gap}) {
		t.Errorf("%d parts and gaps %v, want 3 parts with a gap between each two", len(p.got), gaps)
	}
}

func TestSendPartsStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var p parts
	send := func(ctx context.Context, b []byte) error {
		if len(p.got) == 1 {
			cancel()
		}
		return p.send(ctx, b)
	}
	err := sendParts(ctx, make([]byte, 10), SysexOptions{Part: 2, Progress: func(int, int) {}}, send)
	if !errors.Is(err, context.Canceled) || len(p.got) != 2 {
		t.Errorf("got %v after %d parts, want context.Canceled after 2", err, len(p.got))
	}
}
