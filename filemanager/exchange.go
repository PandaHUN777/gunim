package filemanager

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/driver"
	"github.com/marrasen/gunim/input"
	"github.com/marrasen/gunim/zipcrypt"
)

// Files to and from the user's computer, for a window in a browser,
// which has none of the computer's folders, or a sandboxed one on a
// desktop ([Options.Sandboxed]): Upload puts files the user
// picks, or drops on the window, into a folder, and Download saves items
// where the user says, a folder or several items as one zip. Each is an
// operation of the window, with its card, and reads and writes a piece
// at a time, so no file is ever whole in memory.

// UploadDropped says files of the user's computer were dropped on the
// folder Into: Token names those a browser handed over as streams, as the
// view put them aside, and Paths those a desktop names, in a sandboxed
// window.
type UploadDropped struct {
	Into  string
	Token int
	Paths []string
}

func init() { gunim.RegisterType[UploadDropped]("files.uploaddropped") }

// inMemoryMost is the largest download a browser that holds it in memory
// until it is whole is given.
const inMemoryMost = 512 << 20

// dropped holds the files of drops, as the view puts them aside, until
// the window takes them: what crosses to the window is a number, as a
// file in a browser can cross nothing else. Those not taken within
// droppedFor are let go of.
var dropped struct {
	mu   sync.Mutex
	next int
	held map[int][]*input.Stream
}

const droppedFor = time.Minute

// holdDropped puts streams aside, and returns the number they are taken
// by.
func holdDropped(streams []*input.Stream) int {
	dropped.mu.Lock()
	defer dropped.mu.Unlock()
	if dropped.held == nil {
		dropped.held = map[int][]*input.Stream{}
	}
	dropped.next++
	n := dropped.next
	dropped.held[n] = streams
	time.AfterFunc(droppedFor, func() { closeStreams(takeDropped(n)) })
	return n
}

// takeDropped takes the streams put aside as n, or none where they were
// taken or let go of.
func takeDropped(n int) []*input.Stream {
	dropped.mu.Lock()
	defer dropped.mu.Unlock()
	s := dropped.held[n]
	delete(dropped.held, n)
	return s
}

// closeStreams closes streams not to be read.
func closeStreams(streams []*input.Stream) {
	for _, s := range streams {
		_ = s.Close()
	}
}

// localStreams are the files at paths on this computer, as streams that
// open each as it is first read, so a drop of many holds few open. A
// folder fails as one, with input.ErrFolder, as a browser's does, and one
// that cannot be read fails at its first Read.
func localStreams(paths []string) []*input.Stream {
	out := make([]*input.Stream, 0, len(paths))
	for _, p := range paths {
		name := filepath.Base(p)
		info, err := os.Stat(p)
		switch {
		case err != nil:
			out = append(out, input.NewStream(name, "", -1, &localFile{err: err}))
		case info.IsDir():
			out = append(out, input.NewStream(name, "", -1, &localFile{err: input.ErrFolder}))
		default:
			out = append(out, input.NewStream(name, "", info.Size(), &localFile{path: p}))
		}
	}
	return out
}

// localFile is a file of this computer, opened as it is first read, or
// failing with err.
type localFile struct {
	path string
	f    *os.File
	err  error
}

// Read implements [io.Reader], opening the file first.
func (l *localFile) Read(b []byte) (int, error) {
	if l.err != nil {
		return 0, l.err
	}
	if l.f == nil {
		if l.f, l.err = os.Open(l.path); l.err != nil {
			return 0, l.err
		}
	}
	return l.f.Read(b)
}

// Close implements [io.Closer]; a file never opened has nothing to
// close.
func (l *localFile) Close() error {
	if l.f == nil {
		return nil
	}
	err := l.f.Close()
	l.f, l.err = nil, os.ErrClosed
	return err
}

// uploadPaths uploads the files at paths on this computer, after streams,
// into the folder into, as Upload does. It reads what they are off the
// serve loop.
func (a *app) uploadPaths(into string, paths []string, streams ...*input.Stream) {
	paths = slices.Clone(paths)
	a.ops.wg.Go(func() {
		streams = append(streams, localStreams(paths)...)
		// Files not read yet hold nothing open, so a window closed
		// meanwhile leaves nothing behind.
		a.post(func() { a.uploadInto(into, streams) })
	})
}

// handleExchange takes the intents of uploads and downloads.
func (a *app) handleExchange(in gunim.Intent) bool {
	switch v := in.(type) {
	case UploadDropped:
		streams := takeDropped(v.Token)
		if len(v.Paths) == 0 {
			a.uploadInto(v.Into, streams)
			break
		}
		a.uploadPaths(v.Into, v.Paths, streams...)
	case Command:
		switch v.Name {
		case CmdUpload:
			if !a.readOnlyHere(v.Name) {
				a.chooseUploads()
			}
		case CmdDownload:
			a.download(a.selectedPaths())
		default:
			return false
		}
	default:
		return false
	}
	return true
}

// chooseUploads asks the user for files, and uploads them into the
// folder showing. It asks at once, in the click, which a browser shows
// its picker in only.
func (a *app) chooseUploads() {
	into, c := a.nav.path, a.c.c
	if into == "" || !a.c.on {
		return
	}
	go func() {
		streams, err := c.ChooseStreams(a.ctx, driver.ChooseOptions{Title: "Upload Files", Multiple: true})
		a.post(func() {
			switch {
			case errors.Is(err, driver.ErrNoGesture):
				a.fail("The browser showed no files to choose. Click Upload files again.")
			case errors.Is(err, context.Canceled) || errors.Is(err, gunim.ErrWindowClosed):
				closeStreams(streams)
			case err != nil:
				closeStreams(streams)
				a.fail("Choosing files to upload: " + err.Error())
			default:
				a.uploadInto(into, streams)
			}
		})
	}()
}

// uploadInto writes streams into the folder into, as an operation of the
// window, asking about a name that is taken. Each is written to a part
// file beside it first, so one cut short never looks whole.
func (a *app) uploadInto(into string, streams []*input.Stream) {
	if len(streams) == 0 {
		return
	}
	switch {
	case a.shell.ReadOnly:
		a.refuseReadOnly()
	case a.aboveTop(into):
		a.refuseAbove(into)
	case a.archiveOf(into, true) != "":
		a.refuseArchive(a.archiveOf(into, true))
	default:
		a.startUploadInto(into, streams)
		return
	}
	closeStreams(streams)
}

// startUploadInto runs the upload of streams into the folder into.
func (a *app) startUploadInto(into string, streams []*input.Stream) {
	names := make([]string, len(streams))
	for i, s := range streams {
		names[i] = s.Name
	}
	what, where := whatIn(a.ps, names), a.placeName(into)
	id, ctx, _ := a.newOp("Uploading "+what+" to "+where, OpCopy)
	r := a.ops.running[id]
	r.pause = &pauseGate{}
	r.from, r.to = "This computer", where
	ask := func(ctx context.Context, c clash) (answer, error) { return a.askClash(ctx, id, c) }
	e := env{fs: a.fs, ask: ask, pause: r.pause, report: func(p progress) { a.post(func() { a.progressed(id, p) }) }}
	a.ops.wg.Go(func() {
		run := (&runner{ctx: ctx, env: e, rec: record{kind: OpCopy}}).spreading()
		landed, folders, bad, err := run.uploadAll(streams, into)
		run.stop()
		run.tell(true)
		stopped := ctx.Err() != nil
		a.post(func() { a.uploadEnded(id, into, what, landed, folders, bad, err, stopped) })
	})
}

// uploadEnded takes the end of upload id into the folder into, which
// put the files landed there and left out skipped, those that were no
// files, as folders are.
func (a *app) uploadEnded(id int, into, what string, landed, folders, bad []string, err error, stopped bool) {
	r, ok := a.ops.running[id]
	if !ok {
		return
	}
	delete(a.ops.running, id)
	r.cancel()
	a.dropDialogs(id)
	n := Notice{Title: "Uploaded " + what + " to " + a.placeName(into), Kind: "success"}
	var left []string
	if len(folders) > 0 {
		left = append(left, "Left out "+whatIn(a.ps, folders)+": only files can be uploaded, not folders.")
	}
	if len(bad) > 0 {
		left = append(left, "Left out "+strings.Join(bad, ", ")+".")
	}
	skipped := len(left) > 0
	if skipped {
		n.Body, n.Kind = strings.Join(left, " "), "warning"
	}
	switch {
	case stopped || errors.Is(err, context.Canceled) || errors.Is(err, errStopped):
		a.endCard(r, false, Notice{})
		a.patch(Notice{Title: "Stopped: " + r.title, Body: plural(len(landed), "file") + " uploaded before it stopped.",
			Kind: "warning"})
	case err != nil:
		a.endCard(r, false, Notice{})
		a.showError(ErrorBox{Title: "The upload stopped", Body: err.Error()})
	case !a.endCard(r, !skipped, n) || skipped:
		a.patch(n)
	}
	if a.ps.Same(into, a.nav.path) {
		a.nav.pick = nil
		for _, p := range landed {
			a.nav.pick = append(a.nav.pick, a.ps.Base(p))
		}
	}
	a.relist()
	a.touched(job{dest: into})
}

// uploadAll writes each of streams into the folder dest, and returns the
// paths written, the names of those that were folders, and those left out
// for their names, with why. It closes every stream.
func (r *runner) uploadAll(streams []*input.Stream, dest string) (landed, folders, badNames []string, err error) {
	defer closeStreams(streams)
	r.p.itemsTotal = len(streams)
	for _, s := range streams {
		if s.Size > 0 {
			r.p.bytesTotal += s.Size
		}
	}
	ps := r.env.fs.Paths()
	if len(streams) > 1 {
		if err := r.readTaken(dest); err != nil {
			return landed, folders, badNames, err
		}
	}
	put := func(to string) {
		landed = append(landed, to)
		r.p.items++
		r.tell(false)
	}
	for _, s := range streams {
		if err := r.ctx.Err(); err != nil {
			return landed, folders, badNames, err
		}
		var to string
		var sent bool
		if nerr := checkName(ps, s.Name); nerr != nil {
			badNames = append(badNames, s.Name+" ("+nerr.Error()+")")
		} else {
			to, sent, err = r.uploadOne(s, dest, put)
		}
		_ = s.Close()
		switch {
		case errors.Is(err, input.ErrFolder):
			folders, err = append(folders, s.Name), nil
		case err != nil:
			return landed, folders, badNames, err
		case sent:
			// Counted once it lands.
			continue
		case to != "":
			landed = append(landed, to)
		}
		r.p.items++
		r.tell(false)
	}
	return landed, folders, badNames, r.land()
}

// uploadOne writes s into the folder dest, and returns where it went, or
// "" where the user skipped it. Its first bytes are read before anything
// is asked or made, so a folder dropped is found to be one first, and
// fails with input.ErrFolder. A file whole in those first bytes is sent
// alongside others where the file system is a Spreader: sent says so,
// and put hears where it went once it lands.
func (r *runner) uploadOne(s *input.Stream, dest string, put func(to string)) (to string, sent bool, err error) {
	to, from, whole, replace, err := r.uploadStart(s, dest)
	if err != nil || to == "" {
		return to, false, err
	}
	if whole != nil && r.fl != nil {
		if err := r.claim(to); err != nil {
			return "", false, err
		}
		err := r.fly(func(context.Context) error {
			return r.uploadWrite(bytes.NewReader(whole), s.Name, dest, to, replace, false)
		}, func() {
			r.p.bytes += int64(len(whole))
			put(to)
		})
		return to, true, err
	}
	return to, false, r.uploadWrite(from, s.Name, dest, to, replace, true)
}

// uploadStart reads the first bytes of s, and works out where in the folder
// dest it goes, asking about a clash: "" where the user skipped it. whole
// holds all of it, where that is all there was.
func (r *runner) uploadStart(s *input.Stream, dest string) (to string, from io.Reader, whole []byte, replace bool, err error) {
	fsys := r.env.fs
	ps := fsys.Paths()
	to = ps.Join(dest, s.Name)
	r.p.current = to
	r.tell(false)
	first := make([]byte, 64<<10)
	n, rerr := io.ReadFull(s, first)
	switch {
	case errors.Is(rerr, io.EOF), errors.Is(rerr, io.ErrUnexpectedEOF):
		// All of it is in hand.
		whole = first[:n]
	case errors.Is(rerr, input.ErrFolder):
		return "", nil, nil, false, input.ErrFolder
	case rerr != nil:
		return "", nil, nil, false, fmt.Errorf("reading %s: %w", s.Name, rerr)
	}
	from = io.MultiReader(bytes.NewReader(first[:n]), s)
	if rerr != nil {
		from = bytes.NewReader(first[:n])
	}
	if r.claimed(to) {
		// A file on its way goes there: what is there is known once it lands.
		if err := r.land(); err != nil {
			return "", nil, nil, false, err
		}
	}
	if r.free(to) {
		return to, from, whole, false, nil
	}
	if old, err := fsys.Lstat(to); err == nil {
		ans, err := r.decide(clash{dst: to, sameKind: !old.IsDir(), from: ItemFacts(max(s.Size, 0), false, time.Time{})})
		if err != nil {
			return "", nil, nil, false, err
		}
		switch ans.choice {
		case choiceSkip:
			return "", nil, nil, false, nil
		case choiceKeepBoth:
			if to, err = r.freeName(to); err != nil {
				return "", nil, nil, false, err
			}
		default:
			replace = true
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", nil, nil, false, fmt.Errorf("writing %s: %w", ps.Show(to), err)
	}
	return to, from, whole, replace, nil
}

// uploadWrite writes what from reads of the file called name to to, in
// the folder dest, through a part file, counting the bytes where count is
// set.
func (r *runner) uploadWrite(from io.Reader, name, dest, to string, replace, count bool) error {
	fsys := r.env.fs
	ps := fsys.Paths()
	out, part, err := createTemp(fsys, dest, ".files-*.part")
	if err != nil {
		return fmt.Errorf("writing %s: %w", ps.Show(to), err)
	}
	// What failed takes its part file with it, where the file system
	// still answers.
	if count {
		err = r.pourAs(out, from, name, ps.Show(to), true)
	} else {
		_, err = io.Copy(out, from)
		if err != nil {
			err = fmt.Errorf("writing %s: %w", ps.Show(to), err)
		}
	}
	if err != nil {
		return errors.Join(err, out.Close(), fsys.Remove(part))
	}
	if err := out.Close(); err != nil {
		return errors.Join(fmt.Errorf("writing %s: %w", ps.Show(to), err), fsys.Remove(part))
	}
	if !replace {
		// Made meanwhile, it is not written over.
		if _, err := fsys.Lstat(to); err == nil {
			return errors.Join(fmt.Errorf("%s already exists", ps.Show(to)), fsys.Remove(part))
		}
	}
	if err := fsys.Rename(part, to); err != nil {
		return errors.Join(fmt.Errorf("writing %s: %w", ps.Show(to), err), fsys.Remove(part))
	}
	return nil
}

// decide asks the user about a clash, unless an answer for all of them
// was given.
func (r *runner) decide(c clash) (answer, error) {
	if r.all != nil {
		return *r.all, nil
	}
	if r.env.ask == nil {
		return answer{choice: choiceKeepBoth}, nil
	}
	ans, err := r.env.ask(r.ctx, c)
	if err != nil {
		return answer{}, err
	}
	if ans.all {
		r.all = &ans
	}
	return ans, nil
}

// download saves the items at paths on the user's computer: one file as
// it is, and a folder, or several items, as one zip. It asks where at
// once, in the click, which a browser shows its dialog in only.
func (a *app) download(paths []string) {
	if len(paths) == 0 || !a.c.on {
		return
	}
	paths = slices.Clone(paths)
	es := a.selectedEntries()
	// A file goes as it is, an archive too, though the window walks into
	// it.
	one := len(paths) == 1 && len(es) == 1 && !es[0].Dir
	// The far file system names the file, and the name may lead
	// elsewhere, or hide what the file is: it is cleaned first.
	name := a.ps.Base(paths[0])
	if !one {
		name = zipName(a.ps, paths)
	}
	name = safeSaveName(name)
	c := a.c.c
	go func() {
		f, err := c.SaveStream(a.ctx, driver.SaveOptions{Title: "Download", Name: name, Untrusted: true})
		a.post(func() {
			switch {
			case err == nil && f == nil:
			case errors.Is(err, context.Canceled) || errors.Is(err, gunim.ErrWindowClosed):
			case err != nil:
				a.fail("Downloading " + name + ": " + err.Error())
			default:
				a.startDownload(f, paths, one)
			}
		})
	}()
}

// startDownload writes the items at paths into f, which the user chose:
// the one file itself where one says so, and otherwise a zip of them.
func (a *app) startDownload(f driver.SavedFile, paths []string, one bool) {
	what, from := a.what(paths), a.placeName(a.ps.Dir(paths[0]))
	id, ctx, _ := a.newOp("Downloading "+what, OpCopy)
	r := a.ops.running[id]
	r.pause = &pauseGate{}
	r.from, r.to = from, "This computer"
	// What a window that behaves as a page in a browser shows is of a far
	// file system that is not trusted.
	e := env{fs: a.fs, pause: r.pause, report: func(p progress) { a.post(func() { a.progressed(id, p) }) },
		untrusted: a.sandboxed()}
	held := driver.HeldInMemory(f)
	a.ops.wg.Go(func() {
		run := (&runner{ctx: ctx, env: e, rec: record{kind: OpCopy}}).spreading()
		err := run.downloadTo(f, paths, one, held)
		run.stop()
		run.tell(true)
		stopped := ctx.Err() != nil
		a.post(func() { a.downloadEnded(id, f.Name(), err, stopped) })
	})
}

// downloadSlack is how far past its size a file downloaded alone may
// grow while it is read, as a log written to meanwhile does.
const downloadSlack = 1 << 20

// cappedReader reads r, and fails once more than left bytes come.
type cappedReader struct {
	r          io.Reader
	left, size int64
	what       string
}

// Read implements [io.Reader].
func (c *cappedReader) Read(b []byte) (int, error) {
	if c.left <= 0 {
		// One byte more tells a file that ends here from one that goes on.
		var one [1]byte
		if n, err := c.r.Read(one[:]); n > 0 {
			return 0, fmt.Errorf("%s grew past its size of %s while it downloaded, so the download stopped", c.what,
				humanBytes(c.size))
		} else if err != nil {
			return 0, err
		}
		return 0, nil
	}
	if int64(len(b)) > c.left {
		b = b[:c.left]
	}
	n, err := c.r.Read(b)
	c.left -= int64(n)
	return n, err
}

// tooLarge is a download larger than a browser that holds it in memory
// is given: what it is, and how large.
type tooLarge struct{ what string }

func (t *tooLarge) Error() string { return t.what }

// downloadTo writes the items at paths into f, and ends f: closed once
// whole, and taken away where it is not. held says f is held in memory
// until it is whole, which only so much is given.
func (r *runner) downloadTo(f driver.SavedFile, paths []string, one, held bool) error {
	err := r.downloadAll(f, paths, one, held)
	if err != nil {
		return errors.Join(err, f.Remove())
	}
	if err := f.Close(); err != nil && !errors.Is(err, driver.ErrMayNotBeKept) {
		return err
	}
	return nil
}

func (r *runner) downloadAll(f io.Writer, paths []string, one, held bool) error {
	fsys := r.env.fs
	ps := fsys.Paths()
	if one {
		info, err := fsys.Stat(paths[0])
		if err != nil {
			return fmt.Errorf("reading %s: %w", ps.Show(paths[0]), err)
		}
		if held && info.Size() > inMemoryMost {
			return &tooLarge{ps.Base(paths[0]) + " is " + humanBytes(info.Size())}
		}
		r.p.itemsTotal, r.p.bytesTotal, r.p.current = 1, info.Size(), paths[0]
		in, err := fsys.Open(paths[0])
		if err != nil {
			return fmt.Errorf("reading %s: %w", ps.Show(paths[0]), err)
		}
		// A far file that goes on past its size, as a pipe can, would
		// fill the disk: it stops a little after.
		capped := &cappedReader{r: in, left: info.Size() + downloadSlack, what: ps.Show(paths[0]), size: info.Size()}
		err = r.pourAs(f, capped, ps.Show(paths[0]), "the download", true)
		if cerr := in.Close(); err == nil && cerr != nil {
			err = fmt.Errorf("reading %s: %w", ps.Show(paths[0]), cerr)
		}
		r.p.items = 1
		return err
	}
	if err := r.planBytes(paths); err != nil {
		return err
	}
	if held && r.p.bytesTotal > inMemoryMost {
		return &tooLarge{whatIn(ps, paths) + " come to " + humanBytes(r.p.bytesTotal)}
	}
	zw := zipcrypt.NewWriter(zip.NewWriter(f), "")
	for _, src := range paths {
		if err := r.zipTree(zw, src, ""); err != nil {
			return errors.Join(err, zw.Close())
		}
	}
	return zw.Close()
}

// downloadEnded takes the end of download id, of the file the browser
// keeps as name.
func (a *app) downloadEnded(id int, name string, err error, stopped bool) {
	r, ok := a.ops.running[id]
	if !ok {
		return
	}
	delete(a.ops.running, id)
	r.cancel()
	a.dropDialogs(id)
	var large *tooLarge
	switch {
	case stopped || errors.Is(err, context.Canceled):
		a.endCard(r, false, Notice{})
		a.patch(Notice{Title: "Stopped: " + r.title, Kind: "warning"})
	case errors.As(err, &large):
		a.endCard(r, false, Notice{})
		a.showError(ErrorBox{Title: "Too large to download here",
			Body: large.what + ". This browser keeps a download in memory until it is whole, and takes at most " +
				humanBytes(inMemoryMost) + " so. Chrome and Edge save a download as it comes."})
	case err != nil:
		a.endCard(r, false, Notice{})
		a.showError(ErrorBox{Title: "The download stopped", Body: err.Error()})
	default:
		n := Notice{Title: "Downloaded " + name, Kind: "success"}
		if !a.endCard(r, true, n) {
			a.patch(n)
		}
	}
}
