// Package single keeps one copy of a program running for a user: a copy
// started while another runs hands its command line to that one, which
// opens a window for it, and ends. One process then holds the program's
// windows, its files and whatever it runs beside it, as a backend, and an
// update replaces the one copy running, not one of several.
//
// The one running listens on the loopback address, on a port it writes
// in a file only the user can read, with a random token. Each side
// proves to the other that it knows the token before the command line
// is sent, with an HMAC of a random nonce from the other side, so the
// token itself never crosses the connection. Nothing else on the
// machine can open windows through the one running without reading
// that file, and a copy starting sends its command line to nothing
// that cannot prove it read the file: not to another user's program
// that listens on the port of a copy that crashed.
package single

import (
	"bufio"
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// File is where the one running says where it listens, in the
// program's own directory, which the caller passes as dir.
const File = "running.json"

// Handover is a command line handed to the one running: the arguments,
// and the folder it was started in. Take says whether the one running
// took it: one on its way out does not, and the copy handing it over
// then runs as the one.
type Handover struct {
	Args []string   `json:"args"`
	Dir  string     `json:"dir"`
	Take func(bool) `json:"-"`
}

// running is what the file says. Started is when the process numbered
// PID started, where the system tells it, so a copy starting can tell
// the one running from another process given its number after it
// ended. Zero is unknown.
type running struct {
	Addr    string `json:"addr"`
	Token   string `json:"token"`
	PID     int    `json:"pid"`
	Started int64  `json:"started,omitempty"`
}

// A handover goes in four steps, each a line:
//
//  1. The copy starting sends hello with a random nonce of its own:
//     {"hello":"<64 hex digits>"}.
//  2. The one running answers with the HMAC of that nonce under the
//     token, and a random nonce of its own: "<64 hex> <64 hex>".
//  3. The copy starting checks the HMAC, and only then sends the HMAC
//     of the second nonce under the token, "<64 hex>", and the
//     Handover as JSON.
//  4. The one running checks that HMAC, reads the Handover, and
//     answers "ok" once it has taken it.
//
// Each HMAC is SHA-256 over a label of its own and the nonce, so what
// one side proves cannot be replayed as the other's proof. A copy
// running from before these steps drops the hello, and the copy
// starting then runs as the one.
const (
	helloStart  = `{"hello":"`
	helloEnd    = "\"}\n"
	nonceSize   = 32
	runningMark = "gunim single: the one running"
	handingMark = "gunim single: a copy handing over"
)

// helloSize is the length of the hello line, and answerSize of the
// answer to it, newlines included.
const (
	helloSize  = len(helloStart) + 2*nonceSize + len(helloEnd)
	answerSize = 2*sha256.Size + 1 + 2*nonceSize + 1
	proofSize  = 2*sha256.Size + 1
)

// mac is the HMAC that proves the token, in hex, of nonce under mark.
func mac(token, mark string, nonce []byte) []byte {
	m := hmac.New(sha256.New, []byte(token))
	m.Write([]byte(mark))
	m.Write([]byte{0})
	m.Write(nonce)
	return []byte(hex.EncodeToString(m.Sum(nil)))
}

// newNonce returns nonceSize random bytes.
func newNonce() ([]byte, error) {
	n := make([]byte, nonceSize)
	_, err := rand.Read(n)
	return n, err
}

// Running reports whether a copy of the program is running for dir.
func Running(dir string) bool {
	raw, err := os.ReadFile(filepath.Join(dir, File))
	if err != nil {
		return false
	}
	var r running
	return json.Unmarshal(raw, &r) == nil && alive(r.PID)
}

// handTime is how long a handover waits for the one running to answer.
const handTime = 3 * time.Second

// Hand hands h to the copy running for dir, and reports whether one
// took it. With none running, or one that does not answer, it reports
// false, and the caller runs as the one. What listens on the port in
// the file but does not prove the token, such as a copy running from
// before the proof, gets nothing: Hand reports false with an error,
// and the caller runs as the one then too. A handover whose encoding is
// longer than maxLine is not sent, and Hand returns an error.
func Hand(dir string, h Handover) (bool, error) {
	raw, err := os.ReadFile(filepath.Join(dir, File))
	if err != nil {
		return false, nil
	}
	var r running
	if json.Unmarshal(raw, &r) != nil || r.Addr == "" || !alive(r.PID) {
		// Left by a copy that ended without taking it with it: whatever
		// listens on that port now is not the program.
		return false, nil
	}
	if r.Started != 0 {
		if now := started(r.PID); now != 0 && now != r.Started {
			// The copy that wrote the file ended, and the system gave its
			// number to another process.
			return false, nil
		}
	}
	msg, err := json.Marshal(h)
	if err != nil {
		return false, err
	}
	if proofSize+len(msg)+1 > maxLine {
		return false, fmt.Errorf("the command line is %d bytes encoded, more than the %d a handover carries", len(msg)+1, maxLine-proofSize)
	}
	ours, err := newNonce()
	if err != nil {
		return false, err
	}
	d := net.Dialer{Timeout: handTime}
	conn, err := d.DialContext(context.Background(), "tcp", r.Addr)
	if err != nil {
		// Gone without taking the file with it.
		return false, nil
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(handTime))
	if _, err := conn.Write([]byte(helloStart + hex.EncodeToString(ours) + helloEnd)); err != nil {
		return false, nil
	}
	// Only the two short lines are read back: whatever answers has no
	// way to make this copy hold more. The one running answers the hello
	// at once, so what is silent for proveTime is not it, and this copy
	// runs as the one without waiting the whole handTime.
	in := bufio.NewReader(io.LimitReader(conn, int64(answerSize+len("ok\n"))))
	_ = conn.SetReadDeadline(time.Now().Add(min(proveTime, handTime)))
	answer, err := in.ReadString('\n')
	_ = conn.SetReadDeadline(time.Now().Add(handTime))
	theirs, proven := checkAnswer(answer, r.Token, ours)
	if !proven {
		// A copy running from before the proof drops the hello, and
		// whatever else listens on the port cannot prove the token: the
		// command line goes to neither.
		if err != nil {
			return false, fmt.Errorf("what listens at %s did not prove it is the copy running: %w", r.Addr, err)
		}
		return false, fmt.Errorf("what listens at %s did not prove it is the copy running: it answered %q", r.Addr, answer)
	}
	letToFront(r.PID)
	out := slices.Concat(mac(r.Token, handingMark, theirs), []byte("\n"), msg, []byte("\n"))
	if _, err := conn.Write(out); err != nil {
		return false, nil
	}
	line, err := in.ReadString('\n')
	if err != nil || line != "ok\n" {
		return false, fmt.Errorf("the copy already running did not take the command line: %q", line)
	}
	return true, nil
}

// checkAnswer reports whether answer proves the token for the nonce
// ours, and returns the nonce the one running sent for the copy
// starting to prove the token in turn.
func checkAnswer(answer, token string, ours []byte) ([]byte, bool) {
	proof, theirs, ok := strings.Cut(strings.TrimSuffix(answer, "\n"), " ")
	if !ok || len(answer) != answerSize {
		return nil, false
	}
	if subtle.ConstantTimeCompare([]byte(proof), mac(token, runningMark, ours)) != 1 {
		return nil, false
	}
	nonce, err := hex.DecodeString(theirs)
	if err != nil || len(nonce) != nonceSize {
		return nil, false
	}
	return nonce, true
}

// maxLine is the longest handover line the one running reads,
// newline included. Linux's default 2 MiB of arguments fits in it even
// with every byte escaped to six, as JSON does with &, < and >.
const maxLine = 16 << 20

// maxProving is how many connections the one running keeps while they
// have not proved the token: a new one closes the oldest.
const maxProving = 64

// proveTime is how long the one running waits for a connection to prove
// the token, and readTime how long it then waits for the whole line.
// Listen reads them once, as it starts, so a test can change them while
// another test's connections are still being served.
var (
	proveTime = time.Second
	readTime  = handTime
)

// proving holds the connections that have not proved the token yet,
// oldest first.
type proving struct {
	mu    sync.Mutex
	conns []net.Conn
}

// add keeps conn, closing the oldest kept when maxProving are.
func (p *proving) add(conn net.Conn) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.conns) == maxProving {
		_ = p.conns[0].Close()
		p.conns = p.conns[1:]
	}
	p.conns = append(p.conns, conn)
}

// done lets conn go, if it is kept.
func (p *proving) done(conn net.Conn) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if i := slices.Index(p.conns, conn); i >= 0 {
		p.conns = slices.Delete(p.conns, i, i+1)
	}
}

// Listen makes this the copy running for dir, and sends what later
// ones hand it on the channel, each to be answered with Take, until
// stop is called or ctx ends. stop takes the file away, unless another
// has written it since, before it returns.
func Listen(ctx context.Context, dir string) (handovers <-chan Handover, stop func(), err error) {
	token := make([]byte, 32)
	if _, err := rand.Read(token); err != nil {
		return nil, nil, err
	}
	var lc net.ListenConfig
	l, err := lc.Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return nil, nil, err
	}
	r := running{Addr: l.Addr().String(), Token: hex.EncodeToString(token), PID: os.Getpid(), Started: started(os.Getpid())}
	raw, err := json.Marshal(r)
	if err != nil {
		_ = l.Close()
		return nil, nil, err
	}
	path := filepath.Join(dir, File)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		_ = l.Close()
		return nil, nil, err
	}
	// Written whole, then moved into place, so a copy starting reads
	// all of it or none. Each copy writes a part of its own, so two
	// starting at once cannot mix their parts.
	if err := writeWhole(path, raw); err != nil {
		_ = l.Close()
		return nil, nil, err
	}
	out := make(chan Handover)
	prove, read := proveTime, readTime
	ctx, cancel := context.WithCancel(ctx)
	var once sync.Once
	stop = func() {
		once.Do(func() {
			cancel()
			_ = l.Close()
			if now, err := os.ReadFile(path); err == nil && bytes.Equal(now, raw) {
				_ = os.Remove(path)
			}
		})
	}
	go func() {
		<-ctx.Done()
		stop()
	}()
	go func() {
		var p proving
		for {
			conn, err := l.Accept()
			if err != nil {
				if errors.Is(err, net.ErrClosed) {
					return
				}
				continue
			}
			p.add(conn)
			go func() {
				defer p.done(conn)
				serve(ctx, conn, r.Token, prove, read, out, func() { p.done(conn) })
			}()
		}
	}()
	return out, stop, nil
}

// writeWhole writes raw to a new file only the user can read, next to
// path, and moves it to path.
func writeWhole(path string, raw []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.part")
	if err != nil {
		return err
	}
	part := f.Name()
	_, err = f.Write(raw)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = rename(part, path)
	}
	if err != nil {
		_ = os.Remove(part)
	}
	return err
}

// renameTime is how long rename keeps trying.
const renameTime = time.Second

// rename moves from to to, trying again for up to renameTime. Windows
// refuses to replace a file while another process replaces it too, as
// when two copies start at once: the second gets "access is denied"
// until the first is done.
func rename(from, to string) error {
	until := time.Now().Add(renameTime)
	for {
		err := os.Rename(from, to)
		if err == nil || time.Now().After(until) {
			return err
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// serve takes one handover, from a copy that proves the token, and
// answers it. It drops a connection that does not prove the token
// within prove, and one whose line is longer than maxLine or does not
// arrive within read. It calls proven once the token is proved.
func serve(
	ctx context.Context, conn net.Conn, token string, prove, read time.Duration, out chan<- Handover, proven func(),
) {
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(handTime))
	_ = conn.SetReadDeadline(time.Now().Add(prove))
	hello := make([]byte, helloSize)
	if _, err := io.ReadFull(conn, hello); err != nil {
		return
	}
	nonce, ok := bytes.CutPrefix(hello, []byte(helloStart))
	nonce, ok2 := bytes.CutSuffix(nonce, []byte(helloEnd))
	if !ok || !ok2 {
		return
	}
	theirs := make([]byte, nonceSize)
	if n, err := hex.Decode(theirs, nonce); err != nil || n != nonceSize {
		return
	}
	ours, err := newNonce()
	if err != nil {
		return
	}
	answer := slices.Concat(mac(token, runningMark, theirs), []byte(" "+hex.EncodeToString(ours)+"\n"))
	if _, err := conn.Write(answer); err != nil {
		return
	}
	proof := make([]byte, proofSize)
	if _, err := io.ReadFull(conn, proof); err != nil ||
		subtle.ConstantTimeCompare(proof, append(mac(token, handingMark, ours), '\n')) != 1 {
		return
	}
	proven()
	_ = conn.SetReadDeadline(time.Now().Add(read))
	line, err := bufio.NewReader(io.LimitReader(conn, int64(maxLine-proofSize))).ReadBytes('\n')
	if err != nil {
		return
	}
	var h Handover
	if json.Unmarshal(line, &h) != nil {
		return
	}
	// Answered once the one running has taken it, or not: never before.
	taken := make(chan bool, 1)
	h.Take = func(ok bool) { taken <- ok }
	select {
	case out <- h:
	case <-ctx.Done():
		return
	}
	select {
	case ok := <-taken:
		if ok {
			_, _ = conn.Write([]byte("ok\n"))
		}
	case <-ctx.Done():
	}
}
