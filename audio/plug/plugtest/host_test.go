package plugtest

import (
	"errors"
	"testing"

	"github.com/marrasen/gunim/audio/plug"
)

func TestShowErrorReachesAnErrorHostAndLogsOnAnyOther(t *testing.T) {
	h := NewHost(&plug.Descriptor{})
	err := errors.New("hej jätte can't read this sound")
	plug.ShowError(h, "Couldn't select Warm pad", err, nil)
	if len(h.Errors) != 1 || h.Errors[0].Title != "Couldn't select Warm pad" || !errors.Is(h.Errors[0].Err, err) {
		t.Fatalf("Errors = %+v, want the one shown", h.Errors)
	}
	// A host with only plug.Host's methods gets a log line.
	plug.ShowError(struct{ plug.Host }{h}, "Couldn't select Warm pad", err, nil)
	if len(h.Errors) != 1 {
		t.Errorf("Errors = %+v, want the bare host's error left out", h.Errors)
	}
}
