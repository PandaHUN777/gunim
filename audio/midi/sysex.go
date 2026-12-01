package midi

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

// ErrBusy is returned by [Out.Send], [Out.Cancel] and [Out.NotesOff] while [Out.SendSysex] sends on that Out, and
// by a second SendSysex on it.
var ErrBusy = errors.New("midi: a sysex is being sent on the port")

// ErrSysexTimeout is returned by [Out.SendSysex] when the system has not said a part was sent well past the time
// it should have taken, as when the device stopped answering.
var ErrSysexTimeout = errors.New("midi: the system never said the sysex was sent")

const (
	// dinByte is how long a byte takes on a 5-pin DIN cable, at 31 250 baud.
	dinByte = 320 * time.Microsecond
	// sysexGrace is how long past its time SendSysex waits for the system to say a part was sent.
	sysexGrace = 2 * time.Second
)

// partTime is how long n bytes take on a 5-pin DIN cable.
func partTime(n int) time.Duration { return time.Duration(n) * dinByte }

// sysexAfter is time.After. Tests set their own clock.
var sysexAfter = time.After

// DefaultSysexPart is the part size [Out.SendSysex] uses where [SysexOptions.Part] is 0.
const DefaultSysexPart = 256

// SysexOptions tells [Out.SendSysex] how to send.
type SysexOptions struct {
	// Part is how many bytes go out at a time, the 0xF0 and 0xF7 included. 0 means [DefaultSysexPart].
	Part int
	// Gap is a pause between parts, for a device that takes a sysex slowly. A negative Gap means no pause.
	//
	// On Linux a Gap of 0 means Part × 320 µs, the time a part takes on a 5-pin DIN cable: the kernel drops a
	// part that overflows the device's output buffer, and says nothing. On Windows and macOS 0 means no pause.
	// On macOS CoreMIDI paces the message itself, and Gap is unused.
	Gap time.Duration
	// Progress, where set, is called as parts go out, with the bytes sent so far and the whole message's
	// length, the 0xF0 and 0xF7 included. It is called on SendSysex's goroutine, with no lock held that
	// another Out or an In needs. It may call Close, which then returns at once, and SendSysex
	// closes the Out as it returns.
	Progress func(sent, total int)
}

// sysexState is an Out's state while SendSysex runs.
type sysexState struct {
	busy atomic.Bool  // a SendSysex runs
	told atomic.Bool  // Progress runs
	gate sync.RWMutex // held by SendSysex, and read-held by each Send, Cancel and NotesOff

	mu    sync.Mutex
	stop  context.CancelFunc // cancels the running SendSysex
	done  chan struct{}      // closed as it returns
	after func() error       // the rest of a Close called from Progress, which SendSysex calls as it returns
}

// SendSysex sends a system exclusive message of data, as [Sysex] makes, in parts, and returns once it has
// been sent, or once ctx is done, which stops it.
//
// Where the system can tell, sent means the bytes have left: on Windows each part is sent before the next goes,
// and on macOS CoreMIDI says when the whole message is out. On Linux it means the sequencer has handed each part
// to the device's driver. Where the system has not said so well past the time a part should take,
// SendSysex returns [ErrSysexTimeout].
//
// While it runs, Send, Cancel and NotesOff on o return [ErrBusy], so no message lands between the parts. Other
// Outs and the Ins carry on. Messages o sent ahead that come due meanwhile wait until the end on Windows, and may
// land between the parts on Linux and macOS: call [Out.Cancel] first, or wait until they have left. A sysex
// stopped part way through is left unfinished; a device drops it at the next status byte. Close stops it too.
func (o *Out) SendSysex(ctx context.Context, data []byte, opt SysexOptions) error {
	if e := o.state.Load(); e != nil {
		return *e
	}
	for _, c := range data {
		if c > 0x7F {
			return fmt.Errorf("midi: a sysex byte is %#x, over 0x7F", c)
		}
	}
	if opt.Part < 0 {
		return fmt.Errorf("midi: a sysex part of %d bytes", opt.Part)
	}
	if opt.Part == 0 {
		opt.Part = DefaultSysexPart
	}
	s := &o.sysex
	progress := opt.Progress
	opt.Progress = func(sent, total int) {
		if progress != nil {
			s.told.Store(true)
			defer s.told.Store(false)
			progress(sent, total)
		}
	}
	if !s.busy.CompareAndSwap(false, true) {
		return ErrBusy
	}
	defer s.busy.Store(false)
	err := o.sendGated(ctx, data, opt)
	s.mu.Lock()
	after := s.after
	s.after = nil
	s.mu.Unlock()
	if after != nil {
		err = errors.Join(err, after())
	}
	return err
}

// sendGated is SendSysex's part that holds the gate.
func (o *Out) sendGated(ctx context.Context, data []byte, opt SysexOptions) error {
	s := &o.sysex
	s.gate.Lock()
	defer s.gate.Unlock()
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	done := make(chan struct{})
	defer close(done)
	s.mu.Lock()
	s.stop, s.done = stop, done
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.stop, s.done = nil, nil
		s.mu.Unlock()
	}()
	// Close may have come before stop was set.
	if e := o.state.Load(); e != nil {
		return *e
	}
	err := o.sys.sendSysex(ctx, o, Sysex(data).AppendTo(nil), opt)
	if e := o.state.Load(); err != nil && e != nil {
		return *e
	}
	return err
}

// stopSysex stops a running SendSysex, and waits until it has returned. Called from its Progress, it waits for
// nothing, leaves after for SendSysex to call as it returns, and says so.
func (o *Out) stopSysex(after func() error) bool {
	s := &o.sysex
	s.mu.Lock()
	stop, done, told := s.stop, s.done, s.told.Load()
	if stop != nil && told && after != nil {
		s.after = after
	}
	s.mu.Unlock()
	if stop == nil {
		return false
	}
	stop()
	if told {
		return after != nil
	}
	<-done
	return false
}

// awaitPart waits until done says a part of n bytes was sent, ctx is done, or the part is overdue.
func awaitPart(ctx context.Context, done <-chan struct{}, n int) error {
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-sysexAfter(partTime(n) + sysexGrace):
		return ErrSysexTimeout
	}
}

// sendParts sends b in parts of opt.Part bytes through send, pausing opt.Gap between them, and tells
// opt.Progress after each.
func sendParts(ctx context.Context, b []byte, opt SysexOptions, send func(context.Context, []byte) error) error {
	for sent := 0; sent < len(b); {
		if sent > 0 && opt.Gap > 0 {
			if err := gapWait(ctx, opt.Gap); err != nil {
				return err
			}
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		n := min(opt.Part, len(b)-sent)
		if err := send(ctx, b[sent:sent+n]); err != nil {
			return err
		}
		sent += n
		opt.Progress(sent, len(b))
	}
	return nil
}

// gapWait waits d, or until ctx is done.
func gapWait(ctx context.Context, d time.Duration) error {
	select {
	case <-sysexAfter(d):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
