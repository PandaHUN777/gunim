//go:build windows

package midi

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"
)

// sink is a device of the test's own: it notes each message, and when
// it came.
type sink struct {
	mu  sync.Mutex
	got []arrival
}

type arrival struct {
	Message
	at time.Time
}

func (k *sink) write(m Message) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.got = append(k.got, arrival{m, time.Now()})
	return nil
}

func (k *sink) arrived() []arrival {
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.Clone(k.got)
}

// fakeOut is an Out whose messages go to a sink, through the thread
// that sends what was sent ahead.
func fakeOut(t *testing.T) (*Out, *sink) {
	t.Helper()
	k := &sink{got: make([]arrival, 0, 1<<16)}
	o := &Out{name: "fake"}
	if err := o.sys.start(o, k.write); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = o.Close() })
	return o, k
}

func TestMessagesSentAheadLeaveAtTheirTime(t *testing.T) {
	o, k := fakeOut(t)
	start := time.Now().Add(30 * time.Millisecond)
	ats := make([]time.Time, 0, 6)
	for _, n := range []int{3, 0, 4, 1, 2, 2} {
		at := start.Add(time.Duration(n) * 7 * time.Millisecond)
		if err := o.Send(at, NoteOn(0, 60+n, 100)); err != nil {
			t.Fatal(err)
		}
		ats = append(ats, at)
	}
	slices.SortFunc(ats, func(a, b time.Time) int { return a.Compare(b) })
	for deadline := time.Now().Add(2 * time.Second); len(k.arrived()) < len(ats) && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}
	got := k.arrived()
	if len(got) != len(ats) {
		t.Fatalf("%d messages left, want %d", len(got), len(ats))
	}
	for i, a := range got {
		if i > 0 && a.Key() < got[i-1].Key() {
			t.Errorf("key %d left after key %d", a.Key(), got[i-1].Key())
		}
		late := a.at.Sub(ats[i])
		t.Logf("key %d left %v after its time", a.Key(), late)
		// Never early; the bound is wide for a busy CI machine.
		if late < 0 || late > 100*time.Millisecond {
			t.Errorf("key %d left %v after its time, want 0 to 100 ms", a.Key(), late)
		}
	}
}

func TestAMessageDueGoesAtOnceAndCancelLetsGoOfTheRest(t *testing.T) {
	o, k := fakeOut(t)
	_ = o.Send(time.Now().Add(time.Hour), NoteOn(0, 1, 1))
	if err := o.Send(time.Time{}, Clock()); err != nil {
		t.Fatal(err)
	}
	if got := k.arrived(); len(got) != 1 || got[0].Kind() != KindClock {
		t.Fatalf("got %v, want the Clock sent before Send returned", got)
	}
	if err := o.Cancel(); err != nil {
		t.Fatal(err)
	}
	if _, ok := o.sys.sched.next(); ok {
		t.Error("a message waits after Cancel")
	}
}

func TestSendingMakesNothing(t *testing.T) {
	o, _ := fakeOut(t)
	if raceOn {
		t.Skip("the race detector allocates of its own")
	}
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	at := time.Now().Add(time.Hour)
	k := 0
	if n := testing.AllocsPerRun(500, func() {
		_ = o.Send(at, NoteOn(0, k%128, 1))
		_ = o.Send(time.Time{}, Clock())
		k++
		if k%100 == 0 {
			_ = o.Cancel()
		}
	}); n != 0 {
		t.Errorf("Send and Cancel made %v things a run, want none", n)
	}
}

// TestTheSystemsPortsList lists the ports, and plays a note on
// Windows' own synth where it is there.
func TestTheSystemsPortsList(t *testing.T) {
	outs, err := Outputs()
	if err != nil {
		t.Fatal(err)
	}
	ins, err := Inputs()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("outputs %q, inputs %q", outs, ins)
	const synth = "Microsoft GS Wavetable Synth"
	if !slices.Contains(outs, synth) {
		t.Skipf("no %s", synth)
	}
	o, err := OpenOut(synth)
	if err != nil {
		// As on a CI machine with no sound device.
		t.Skipf("the synth is listed, and opens on a machine with sound: %v", err)
	}
	defer func() { _ = o.Close() }()
	if err := o.Send(time.Time{}, NoteOn(0, 60, 1)); err != nil {
		t.Error(err)
	}
	if err := o.Send(time.Now().Add(20*time.Millisecond), NoteOff(0, 60, 0)); err != nil {
		t.Error(err)
	}
	if err := o.Send(time.Time{}, Sysex([]byte{0x7E, 0x7F, 0x09, 0x01})); err != nil {
		t.Error(err)
	}
	time.Sleep(50 * time.Millisecond)
}

func TestCloseLetsGoOfTheNotesLeftSounding(t *testing.T) {
	o, k := fakeOut(t)
	_ = o.Send(time.Time{}, NoteOn(0, 60, 100))
	_ = o.Send(time.Now().Add(time.Hour), NoteOff(0, 60, 0))
	if err := o.Close(); err != nil {
		t.Fatal(err)
	}
	got := k.arrived()
	want := []Message{NoteOn(0, 60, 100), NoteOff(0, 60, 0), Control(0, 64, 0)}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i].Status != want[i].Status || got[i].Data1 != want[i].Data1 || got[i].Data2 != want[i].Data2 {
			t.Errorf("message %d: got %v, want %v", i, got[i].Message, want[i])
		}
	}
}

// A port another program holds says so, not a bare number.
func TestABusyPortSaysAnotherProgramMayHoldIt(t *testing.T) {
	t.Parallel()
	for code, want := range map[uintptr]string{
		mmAllocated: "midiInOpen: another program has the port open",
		mmNoMem:     "midiInOpen: the port is busy; another program may have it open",
		99:          "midiInOpen: error 99",
	} {
		if got := mm("midiInOpen", code).Error(); got != want {
			t.Errorf("code %d says %q; want %q", code, got, want)
		}
	}
}

// holdParts has o send its sysex parts to got, each held until a value on release, or until its ctx is done.
func holdParts(o *Out) (got chan []byte, release chan struct{}) {
	got, release = make(chan []byte, 64), make(chan struct{})
	o.sys.part = func(ctx context.Context, b []byte) error {
		got <- slices.Clone(b)
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return got, release
}

func TestSendSysexHoldsItsOwnPortAlone(t *testing.T) {
	o, _ := fakeOut(t)
	other, k := fakeOut(t)
	got, release := holdParts(o)
	progress := make(chan int, 8)
	done := make(chan error)
	go func() {
		done <- o.SendSysex(context.Background(), make([]byte, 8), SysexOptions{
			Part:     4,
			Progress: func(sent, _ int) { progress <- sent },
		})
	}()
	sent := <-got
	if err := o.Send(time.Time{}, Clock()); !errors.Is(err, ErrBusy) {
		t.Errorf("Send on the port mid-sysex says %v, want ErrBusy", err)
	}
	if err := o.SendSysex(context.Background(), []byte{1}, SysexOptions{}); !errors.Is(err, ErrBusy) {
		t.Errorf("a second SendSysex says %v, want ErrBusy", err)
	}
	if err := other.Send(time.Time{}, Clock()); err != nil || len(k.arrived()) != 1 {
		t.Errorf("another port's Send says %v and sent %d, want it sent at once", err, len(k.arrived()))
	}
	release <- struct{}{}
	sent = append(sent, <-got...)
	release <- struct{}{}
	sent = append(sent, <-got...)
	release <- struct{}{}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if p := []int{<-progress, <-progress, <-progress}; !slices.Equal(p, []int{4, 8, 10}) || len(progress) != 0 {
		t.Errorf("progress %v and %d more, want 4, 8, 10", p, len(progress))
	}
	if want := Sysex(make([]byte, 8)).AppendTo(nil); !slices.Equal(sent, want) {
		t.Errorf("sent % x, want % x", sent, want)
	}
	if err := o.Send(time.Time{}, Clock()); err != nil {
		t.Errorf("Send after the sysex says %v", err)
	}
}

func TestSendSysexStopsOnCancelAndOnClose(t *testing.T) {
	o, _ := fakeOut(t)
	got, _ := holdParts(o)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error)
	go func() { done <- o.SendSysex(ctx, make([]byte, 8), SysexOptions{Part: 4}) }()
	<-got
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("a cancelled SendSysex says %v, want context.Canceled", err)
	}
	if err := o.Send(time.Time{}, Clock()); err != nil {
		t.Errorf("Send after a cancelled sysex says %v", err)
	}

	go func() { done <- o.SendSysex(context.Background(), make([]byte, 8), SysexOptions{Part: 4}) }()
	<-got
	if err := o.Close(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, ErrClosed) {
		t.Errorf("a SendSysex stopped by Close says %v, want ErrClosed", err)
	}
}

func TestCancelFromProgressStopsTheSysex(t *testing.T) {
	o, _ := fakeOut(t)
	var parts int
	o.sys.part = func(context.Context, []byte) error {
		parts++
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	err := o.SendSysex(ctx, make([]byte, 8), SysexOptions{Part: 4, Progress: func(int, int) { cancel() }})
	if !errors.Is(err, context.Canceled) || parts != 1 {
		t.Errorf("SendSysex says %v after %d parts, want context.Canceled after 1", err, parts)
	}
	if err := o.Close(); err != nil {
		t.Error(err)
	}
}

func TestAPartWinMMNeverHandsBackTimesOut(t *testing.T) {
	s := outSys{hdr: new(midiHdr)}
	grace := []time.Duration{partTime(100) + sysexGrace, sysexGrace}

	// Overdue, the device is reset, and the part gets sysexGrace more to come back.
	c := useFakeClock(t, nil)
	if held, err := s.waitDone(context.Background(), 100); !held || !errors.Is(err, ErrSysexTimeout) {
		t.Errorf("got held %v, %v; want held, ErrSysexTimeout", held, err)
	}
	if !slices.Equal(c.waits, grace) {
		t.Errorf("waited %v, want %v", c.waits, grace)
	}

	// Cancelled, the device is reset at once.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c = useFakeClock(t, func(d time.Duration) <-chan time.Time {
		if d == sysexGrace {
			ch := make(chan time.Time)
			close(ch)
			return ch
		}
		return nil
	})
	if held, err := s.waitDone(ctx, 100); !held || !errors.Is(err, ErrSysexTimeout) {
		t.Errorf("cancelled, got held %v, %v; want held, ErrSysexTimeout", held, err)
	}
	if !slices.Equal(c.waits, grace) {
		t.Errorf("cancelled, waited %v, want %v", c.waits, grace)
	}

	// Handed back after the reset, the part is no longer held.
	useFakeClock(t, func(d time.Duration) <-chan time.Time {
		if d == sysexGrace {
			s.hdr.flags = mhdrDone
			return nil
		}
		ch := make(chan time.Time)
		close(ch)
		return ch
	})
	if held, err := s.waitDone(context.Background(), 100); held || !errors.Is(err, ErrSysexTimeout) {
		t.Errorf("handed back, got held %v, %v; want not held, ErrSysexTimeout", held, err)
	}
}

func TestAStuckHeaderIsResetBeforeTheDeviceCloses(t *testing.T) {
	s := outSys{hdr: new(midiHdr), stuck: []byte{0xF0, 0xF7}}
	grace := []time.Duration{sysexGrace, sysexGrace}

	// Not handed back: it stays stuck, kept in abandoned since it timed out.
	c := useFakeClock(t, nil)
	s.unstick()
	if s.stuck == nil || !slices.Equal(c.waits, grace) {
		t.Errorf("stuck %v after waits %v; want still stuck after %v", s.stuck, c.waits, grace)
	}

	// Handed back after the reset: it is unprepared.
	useFakeClock(t, func(time.Duration) <-chan time.Time {
		s.hdr.flags = mhdrDone
		return nil
	})
	s.unstick()
	if s.stuck != nil {
		t.Error("a header handed back after the reset is still stuck")
	}
}
