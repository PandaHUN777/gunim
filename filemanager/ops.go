package filemanager

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"slices"
	"strings"
	"sync"
	"time"
)

// OpKind is what a file operation does.
type OpKind uint8

// The file operations.
const (
	OpCopy OpKind = iota
	OpMove
	OpTrash
	OpDelete
	OpRename
	OpNewFolder
	OpUndo
	// OpZip writes items into a new zip file.
	OpZip
	// OpExtract extracts an archive into a new folder.
	OpExtract
)

// job is a file operation to run.
type job struct {
	kind OpKind
	// srcs are the items it works on.
	srcs []string
	// dest is the folder a copy or a move goes into, or the folder a new
	// folder goes in.
	dest string
	// name is the new name of a rename, the name of a new folder, the
	// name of a zip, or of the folder an archive is extracted into, made
	// in dest.
	name string
	// undo is the record an undo reverses.
	undo *record
	// password protects a zip being made, and worked is told once one
	// is made with it.
	password string
	worked   func()
	// outside says srcs name items another program put on the system
	// clipboard as contents, which a copy reads from there, where the
	// clipboard is still as it was at seq.
	outside bool
	seq     uint32
	// cut, where set, is the cut another program left on the system
	// clipboard that a move moves.
	cut *systemCut
}

// step is one item an operation moved or made: what was at from is now at
// to. A new folder has no from, and a trashed item has no to where the
// app cannot take it back out. at is when a trashed item went.
type step struct {
	from, to string
	at       time.Time
}

// record is what an operation did, for undo to reverse.
type record struct {
	kind  OpKind
	steps []step
	// replaced counts the files a copy or a move put in place of others,
	// which undo cannot bring back.
	replaced int
	// left holds, for an undo that stopped, the steps of the record it
	// undid that it did not undo.
	left []step
	// landed holds the names a copy or a move left in its folder, made,
	// merged into or put in place of others, for the window to select.
	landed []string
	// warnings are the items it wrote whole whose permissions or time
	// the file system refused to set, and written counts the files it
	// wrote whole.
	warnings []Warning
	written  int
}

// progress is how far an operation has got.
type progress struct {
	items, itemsTotal int
	bytes, bytesTotal int64
	current           string
	// waiting, when set, says what the operation waits for, in place of
	// how far it has got.
	waiting string
	// counting says it is still finding out how much there is to do, and
	// counted how many items it has found so far.
	counting bool
	counted  int
	// removed of removeTotal originals are taken away, of what a move
	// across volumes copied, and removing says it is at that now.
	removed, removeTotal int
	removing             bool
	// leaps counts the times items or bytes were counted as done that
	// took no work, as those skipped are, which say nothing of the speed.
	leaps int
}

// choice is an answer to a name clash.
type choice uint8

// The answers to a name clash.
const (
	choiceReplace choice = iota
	choiceKeepBoth
	choiceSkip
)

// answer is the user's answer to a name clash; all applies it to every
// clash left in the operation.
type answer struct {
	choice choice
	all    bool
}

// clash is an item going where one of the same name already is.
type clash struct {
	src, dst string
	// sameKind is set when both are folders or both are not, which a
	// replace needs.
	sameKind bool
	// from says what src is where it is no path to read, as for an item
	// in the Recycle Bin.
	from string
	// once says the answer is for this clash alone, as no other is of
	// its kind for sure.
	once bool
}

// errStopped is returned when the user stops an operation at a clash.
var errStopped = errors.New("stopped")

// env is what an operation reaches outside itself.
type env struct {
	// fs is the file system the operation works on, and trash its trash,
	// or nil where it has none. to is the file system a zip is written
	// to, where it is not fs.
	fs    FS
	trash Trasher
	to    FS
	// ask asks the user about a clash, and waits for the answer.
	ask func(ctx context.Context, c clash) (answer, error)
	// password asks for the password of the archive being extracted,
	// again where the last was wrong, and waits for the answer.
	password func(ctx context.Context, wrong bool) (Password, error)
	// report hears how far the operation has got, every reportEvery, or
	// every 50 ms when that is zero.
	report      func(progress)
	reportEvery time.Duration
	// limit, when above zero, holds a copy to that many bytes a second,
	// and across has every move go as one across volumes, by a copy and
	// a delete, for the demo and the tests.
	limit  float64
	across bool
	// untrusted says the operation downloads from a far file system that
	// is not trusted: every file read stops a little past its size, names
	// in a zip are cleaned and made unique, and links are left out.
	untrusted bool
	// pause, when set, holds the operation while it is paused.
	pause *pauseGate
	// outside runs fn with the files the system clipboard holds as
	// contents, for a copy of them.
	outside func(seq uint32, fn func(outsideFiles) error) error
}

// pauseGate holds an operation while it is paused.
type pauseGate struct {
	mu sync.Mutex
	// held is open while the operation is paused, and closed to carry on.
	held chan struct{}
}

// set pauses, or with on false carries on.
func (g *pauseGate) set(on bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	switch {
	case on && g.held == nil:
		g.held = make(chan struct{})
	case !on && g.held != nil:
		close(g.held)
		g.held = nil
	}
}

// wait waits while the operation is paused, or until ctx ends, and
// reports whether it waited.
func (g *pauseGate) wait(ctx context.Context) bool {
	g.mu.Lock()
	held := g.held
	g.mu.Unlock()
	if held == nil {
		return false
	}
	select {
	case <-held:
	case <-ctx.Done():
	}
	return true
}

// runner runs one job.
type runner struct {
	ctx  context.Context
	env  env
	rec  record
	p    progress
	all  *answer
	last time.Time
	// paced counts the bytes copied since paceStart, for env.limit.
	paced     int64
	paceStart time.Time
	// made holds the folders a copy made at the top of what it copies,
	// for the copy to stay out of.
	made []fs.FileInfo
	// buf is what a copy reads into, made once for all its files.
	buf []byte
	// moving is the items a move, or the undo of one, moves in turn.
	moving *moving
	// warned holds where each item's warning is in rec.warnings.
	warned map[string]int
	// fl, where the file system is a Spreader, is the small files the
	// operation has going at once.
	fl *flight
	// emptied is the folders a delete has emptied, to be removed, and
	// folders counts those it has read and not yet removed.
	emptied []*goneDir
	folders int
	// zipAs holds the name in the zip of each item zipEntry named, by its
	// path, and zipTaken those names, in lower case, in a zip of a far
	// file system that is not trusted.
	zipAs    map[string]string
	zipTaken map[string]bool
}

// runJob runs j, stopping at the first error, and returns what it did.
func runJob(ctx context.Context, j job, e env) (record, error) {
	r := &runner{ctx: ctx, env: e, rec: record{kind: j.kind}}
	switch j.kind {
	case OpCopy, OpMove, OpDelete, OpZip, OpExtract:
		r.spreading()
	default:
	}
	var err error
	switch j.kind {
	case OpCopy:
		if j.outside {
			err = r.pasteOutside(j.srcs, j.seq, j.dest)
			break
		}
		err = r.copyAll(j.srcs, j.dest)
	case OpMove:
		err = r.moveAll(j.srcs, j.dest)
	case OpTrash:
		err = r.trashAll(j.srcs)
	case OpDelete:
		err = r.deleteAll(j.srcs)
	case OpRename:
		err = r.rename(j.srcs[0], j.name)
	case OpNewFolder:
		err = r.newFolder(j.dest, j.name)
	case OpUndo:
		err = r.undo(j.undo)
	case OpZip:
		err = r.zipAll(j.srcs, j.dest, j.name, j.password)
	case OpExtract:
		err = r.extractAll(j.srcs[0], j.dest, j.name)
	}
	r.stop()
	r.tell(true)
	return r.rec, err
}

// tell reports progress, at most every reportEvery unless now is set.
func (r *runner) tell(now bool) {
	if r.env.pause != nil && r.env.pause.wait(r.ctx) {
		// The pace starts again from here.
		r.paceStart, r.paced = time.Time{}, 0
	}
	if r.env.report == nil {
		return
	}
	every := r.env.reportEvery
	if every == 0 {
		every = 50 * time.Millisecond
	}
	if t := time.Now(); now || t.Sub(r.last) >= every {
		r.last = t
		r.env.report(r.p)
	}
}

func (r *runner) did(from, to string) { r.rec.steps = append(r.rec.steps, step{from: from, to: to}) }

// measure counts the items and bytes under path, stopping at the first
// error. While the operation is counting, it tells how many it has found.
func (r *runner) measure(path string) (items int, bytes int64, err error) {
	if r.fl != nil {
		return r.measureSpread(path)
	}
	err = walkTree(r.ctx, r.env.fs, path, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("reading %s: %w", p, err)
		}
		if err := r.ctx.Err(); err != nil {
			return err
		}
		items++
		if r.p.counting {
			r.p.counted++
			r.tell(false)
		}
		if d.Type().IsRegular() {
			info, err := d.Info()
			if err != nil {
				return fmt.Errorf("reading %s: %w", p, err)
			}
			bytes += info.Size()
		}
		return nil
	})
	return items, bytes, err
}

// planBytes adds what srcs hold to the totals.
func (r *runner) planBytes(srcs []string) error {
	return r.count(func() error {
		for _, s := range srcs {
			n, b, err := r.measure(s)
			if err != nil {
				return err
			}
			r.p.itemsTotal += n
			r.p.bytesTotal += b
		}
		return nil
	})
}

// count runs fn, which finds out how much there is to do, and has the
// operation say meanwhile that it is counting, not how far it has got.
func (r *runner) count(fn func() error) error {
	r.p.counting, r.p.counted = true, 0
	r.tell(true)
	err := fn()
	r.p.counting = false
	r.tell(true)
	return err
}

// into checks that src on fsys is not a folder that dir lies inside. It
// checks the paths as written and with the links along them followed.
// src itself stays as it is, as a link can go into the folder it leads
// to.
func into(fsys FS, src, dir string) error {
	ps := fsys.Paths()
	followed := ps.Join(realPath(fsys, ps.Dir(src)), ps.Base(src))
	if ps.inside(dir, src) || ps.inside(realPath(fsys, dir), followed) {
		return fmt.Errorf("%s cannot go inside itself", ps.Base(src))
	}
	return nil
}

// freeName returns path on fsys, or path with the first " (n)" that is
// free.
func freeName(fsys FS, path string) (string, error) {
	ps := fsys.Paths()
	dir, base := ps.Split(path)
	for n := 1; ; n++ {
		p := path
		if n > 1 {
			p = ps.Join(dir, numbered(base, n))
		}
		_, err := fsys.Lstat(p)
		if errors.Is(err, fs.ErrNotExist) {
			return p, nil
		}
		if err != nil {
			return "", err
		}
	}
}

// resolve decides where src goes when it goes to dst: dst, or a free name
// beside it, or nowhere. merge says dst is a folder src's contents go
// into, and replace that dst is a file src takes the place of.
func (r *runner) resolve(src, dst string) (to string, skip, merge, replace bool, err error) {
	if r.claimed(dst) {
		// A file on its way goes there: what is there is known once it lands.
		if err := r.land(); err != nil {
			return "", false, false, false, err
		}
	}
	if r.free(dst) {
		return dst, false, false, false, nil
	}
	if _, err := r.env.fs.Lstat(dst); errors.Is(err, fs.ErrNotExist) {
		return dst, false, false, false, nil
	}
	sInfo, err := r.lstat(src)
	if err != nil {
		return "", false, false, false, err
	}
	return r.resolveAs(src, dst, realDir(sInfo), "", &r.all)
}

// resolveAs is resolve for src, a folder where sDir is set, that may be
// on no file system: from then says what it is, for the user to compare,
// where it cannot be read. all holds the answer the user gave for every
// clash of its kind, once given; where it is nil, the clash is of no kind
// for sure, and the user is asked about it alone.
func (r *runner) resolveAs(src, dst string, sDir bool, from string, all **answer) (to string, skip, merge, replace bool, err error) {
	dInfo, err := r.env.fs.Lstat(dst)
	if errors.Is(err, fs.ErrNotExist) {
		return dst, false, false, false, nil
	}
	if err != nil {
		return "", false, false, false, err
	}
	dDir := realDir(dInfo)
	ans := answer{}
	if all != nil && *all != nil {
		ans = **all
	} else {
		if r.env.ask == nil {
			return "", false, false, false, fmt.Errorf("%s already exists", r.env.fs.Paths().Show(dst))
		}
		ans, err = r.env.ask(r.ctx, clash{src: src, dst: dst, sameKind: sDir == dDir, from: from, once: all == nil})
		if err != nil {
			return "", false, false, false, err
		}
		if ans.all && all != nil {
			*all = &ans
		}
	}
	switch ans.choice {
	case choiceSkip:
		return "", true, false, false, nil
	case choiceKeepBoth:
		to, err := freeName(r.env.fs, dst)
		return to, false, false, false, err
	case choiceReplace:
	}
	if sDir != dDir {
		return "", false, false, false, fmt.Errorf("%s cannot replace %s: one is a folder and the other is not", r.env.fs.Paths().Show(src),
			r.env.fs.Paths().Show(dst))
	}
	return dst, false, sDir, !sDir, nil
}

// realDir reports whether info is a folder rather than a link to one.
func realDir(info fs.FileInfo) bool { return info.IsDir() && info.Mode()&fs.ModeSymlink == 0 }

// copyAll copies srcs into dest.
func (r *runner) copyAll(srcs []string, dest string) error {
	if err := r.planBytes(srcs); err != nil {
		return err
	}
	ps := r.env.fs.Paths()
	if len(srcs) > 1 {
		if err := r.readTaken(dest); err != nil {
			return err
		}
	}
	for _, src := range srcs {
		if err := into(r.env.fs, src, dest); err != nil {
			return err
		}
		dst := ps.Join(dest, ps.Base(src))
		var skip, merge, replace bool
		var err error
		if ps.Same(ps.Dir(src), dest) {
			// A copy into the folder it is in takes a name of its own.
			dst, err = r.freeName(dst)
		} else {
			dst, skip, merge, replace, err = r.resolve(src, dst)
		}
		if err != nil {
			return err
		}
		if skip {
			if err := r.skipped(src); err != nil {
				return err
			}
			continue
		}
		if err := r.copyItem(src, dst, nil, merge, replace, true); err != nil {
			return err
		}
		r.rec.landed = append(r.rec.landed, ps.Base(dst))
	}
	return r.land()
}

// skipped counts what src holds as done.
func (r *runner) skipped(src string) error {
	n, b, err := r.measure(src)
	if err != nil {
		return err
	}
	r.p.items += n
	r.p.bytes += b
	r.p.leaps++
	r.tell(false)
	return nil
}

// copyItem copies src, which info describes where it is not nil, to dst,
// into the folder there with merge, or in place of the file there with
// replace. top records dst as made by the operation.
func (r *runner) copyItem(src, dst string, info fs.FileInfo, merge, replace, top bool) error {
	if err := r.ctx.Err(); err != nil {
		return err
	}
	if info == nil {
		var err error
		if info, err = r.lstat(src); err != nil {
			return fmt.Errorf("reading %s: %w", src, err)
		}
	}
	r.p.current = src
	var err error
	switch {
	case info.Mode()&fs.ModeSymlink != 0:
		err = copyLink(r.env.fs, src, dst, replace)
	case info.IsDir():
		if slices.ContainsFunc(r.made, func(m fs.FileInfo) bool { return sameFile(r.env.fs, m, info) }) {
			return fmt.Errorf("%s cannot go inside itself", r.env.fs.Paths().Base(src))
		}
		err = r.copyDir(src, dst, info, merge, top)
	case info.Mode().IsRegular() && r.fl != nil && info.Size() < smallFile:
		if err := r.claim(dst); err != nil {
			return err
		}
		var n int64
		var w Warning
		return r.fly(func(ctx context.Context) error {
			var err error
			n, w, err = sendFile(ctx, r.env.fs, src, dst, info)
			return err
		}, func() {
			r.p.bytes += n
			r.rec.written++
			r.warn(w)
			r.copied(src, dst, merge, replace, top)
		})
	case info.Mode().IsRegular():
		err = r.copyFile(src, dst, info)
	default:
		err = fmt.Errorf("%s is not a file, a folder or a link, and cannot be copied", r.env.fs.Paths().Show(src))
	}
	if err != nil {
		return err
	}
	r.copied(src, dst, merge, replace, top)
	return nil
}

// copied counts src as copied to dst, as copyItem was asked.
func (r *runner) copied(src, dst string, merge, replace, top bool) {
	r.p.items++
	r.tell(false)
	switch {
	case replace:
		r.rec.replaced++
	case top && !merge:
		r.did(src, dst)
	}
}

// copyDir copies the folder src to dst, into the folder there with merge.
// top keeps dst in made, where the copy makes it.
func (r *runner) copyDir(src, dst string, info fs.FileInfo, merge, top bool) error {
	fsys := r.env.fs
	if !merge {
		if err := fsys.Mkdir(dst, info.Mode().Perm()|0o700); err != nil {
			return fmt.Errorf("making %s: %w", dst, err)
		}
		if made, err := fsys.Lstat(dst); err == nil && top {
			r.made = append(r.made, made)
		}
	}
	kids, err := r.readDir(src)
	if err != nil {
		return fmt.Errorf("reading %s: %w", src, err)
	}
	ps := fsys.Paths()
	for _, k := range kids {
		s, d := ps.Join(src, k.Name()), ps.Join(dst, k.Name())
		if !merge {
			info, err := k.Info()
			if err != nil {
				return fmt.Errorf("reading %s: %w", s, err)
			}
			if err := r.copyItem(s, d, info, false, false, false); err != nil {
				return err
			}
			continue
		}
		to, skip, m, rep, err := r.resolve(s, d)
		if err != nil {
			return err
		}
		if skip {
			if err := r.skipped(s); err != nil {
				return err
			}
			continue
		}
		if err := r.copyItem(s, to, nil, m, rep, true); err != nil {
			return err
		}
	}
	if st, ok := optional[Stamper](fsys); ok && !merge {
		// Once what goes in it has landed, as writing in it changes its time.
		return r.later(func() error {
			w := Warning{Path: dst}
			if err := stamped(&w, r.narrow(st, dst, info.Mode()), true); err != nil {
				return fmt.Errorf("setting the mode of %s: %w", dst, err)
			}
			w.Private = w.Mode && closedToOthers(info.Mode())
			if err := stamped(&w, st.Chtimes(dst, info.ModTime()), false); err != nil {
				return fmt.Errorf("setting the time of %s: %w", dst, err)
			}
			r.warn(w)
			return nil
		})
	}
	return nil
}

// narrow takes from the new folder dir the permissions the original, of
// mode, did not grant, where its file system made it with more than it
// was asked for, as a server that ignores the mode does. A folder that
// grants no more is left as it is: the umask, a default ACL and the bits
// it took from its parent, such as setgid, stay. Where it changes the
// mode, it keeps those bits, and the folder stays open to the user, so
// more can go in later.
func (r *runner) narrow(st Stamper, dir string, mode fs.FileMode) error {
	want := mode.Perm() | 0o700
	// A folder that can't be read has nothing to compare with, and stays
	// as it was made.
	if made, err := r.env.fs.Lstat(dir); err == nil && made.Mode().Perm()&^want != 0 {
		keep := made.Mode() & (fs.ModeSetuid | fs.ModeSetgid | fs.ModeSticky)
		return st.Chmod(dir, made.Mode().Perm()&want|keep)
	}
	return nil
}

// errNoLinks says a file system has no links to copy.
var errNoLinks = errors.New("this file system has no links")

// copyLink makes a link at dst on fsys to what the link src points to.
func copyLink(fsys FS, src, dst string, replace bool) error {
	l, ok := optional[Linker](fsys)
	if !ok {
		return fmt.Errorf("copying the link %s: %w", src, errNoLinks)
	}
	target, err := l.Readlink(src)
	if err != nil {
		return fmt.Errorf("reading the link %s: %w", src, err)
	}
	if replace {
		if err := fsys.Remove(dst); err != nil {
			return fmt.Errorf("replacing %s: %w", dst, err)
		}
	}
	if err := l.Symlink(target, dst); err != nil {
		return fmt.Errorf("making the link %s: %w", dst, err)
	}
	return nil
}

// copyBuffer is how much a copy reads at a time.
const copyBuffer = 1 << 20

// copyFile copies the file src to dst through a part file beside dst, so
// dst is never left half written.
func (r *runner) copyFile(src, dst string, info fs.FileInfo) (err error) {
	fsys := r.env.fs
	in, err := fsys.Open(src)
	if err != nil {
		return fmt.Errorf("reading %s: %w", src, err)
	}
	defer func() {
		if cerr := in.Close(); cerr != nil && err == nil {
			err = fmt.Errorf("reading %s: %w", src, cerr)
		}
	}()
	return r.writeFile(in, src, dst, info)
}

// writeFile writes what in reads of src to dst, on the runner's file
// system, through a part file beside dst that it then renames over dst,
// so dst is never left half written. The file takes the mode and the
// time info gives, where the file system can set them. Where it refuses
// to, the file goes in place without them, with a warning.
func (r *runner) writeFile(in io.Reader, src, dst string, info fs.FileInfo) error {
	// One buffer serves every file: a new one for each costs more than
	// many a small file takes to copy.
	if r.buf == nil {
		r.buf = make([]byte, copyBuffer)
	}
	w, err := putFile(r.ctx, r.env.fs, in, src, dst, info, r.buf, func(n int) error {
		r.p.bytes += int64(n)
		r.tell(false)
		return r.pace(n)
	})
	if err != nil {
		return err
	}
	r.rec.written++
	r.warn(w)
	return nil
}

// sendFile copies the small file src to dst on fsys, as copyFile does, on
// a goroutine of its own, and returns the bytes it wrote and what the
// file system refused to set.
func sendFile(ctx context.Context, fsys FS, src, dst string, info fs.FileInfo) (n int64, w Warning, err error) {
	in, err := fsys.Open(src)
	if err != nil {
		return 0, Warning{}, fmt.Errorf("reading %s: %w", src, err)
	}
	defer func() {
		if cerr := in.Close(); cerr != nil && err == nil {
			err = fmt.Errorf("reading %s: %w", src, cerr)
		}
	}()
	// Big enough to read it whole in one go.
	buf := make([]byte, min(max(info.Size(), 4096), copyBuffer))
	w, err = putFile(ctx, fsys, in, src, dst, info, buf, func(k int) error {
		n += int64(k)
		return nil
	})
	return n, w, err
}

// putFile writes what in reads of src to dst on fsys, through a part file
// beside dst that it then renames over dst, reading into buf and telling
// wrote of each piece written. The file takes the mode and the time info
// gives, where fsys can set them, and the warning says what it refused.
func putFile(ctx context.Context, fsys FS, in io.Reader, src, dst string, info fs.FileInfo, buf []byte,
	wrote func(n int) error) (Warning, error) {
	// The part file's name is short, so a dst whose name is near the
	// longest a name can be fits too.
	out, part, err := createTemp(fsys, fsys.Paths().Dir(dst), ".files-*.part")
	if err != nil {
		return Warning{}, fmt.Errorf("writing %s: %w", dst, err)
	}
	to, end := bigWriter(fsys, out, info.Size())
	fail := func(e error) (Warning, error) {
		return Warning{}, errors.Join(e, end(e), out.Close(), fsys.Remove(part))
	}
	for {
		if err := ctx.Err(); err != nil {
			return fail(err)
		}
		n, rerr := in.Read(buf)
		if n > 0 {
			if _, err := to.Write(buf[:n]); err != nil {
				return fail(fmt.Errorf("writing %s: %w", dst, err))
			}
			if err := wrote(n); err != nil {
				return fail(err)
			}
		}
		if errors.Is(rerr, io.EOF) {
			break
		}
		if rerr != nil {
			return fail(fmt.Errorf("reading %s: %w", src, rerr))
		}
	}
	if err := errors.Join(end(nil), out.Close()); err != nil {
		return Warning{}, errors.Join(fmt.Errorf("writing %s: %w", dst, err), fsys.Remove(part))
	}
	w := Warning{Path: dst}
	if st, ok := optional[Stamper](fsys); ok {
		if err := stamped(&w, st.Chmod(part, info.Mode().Perm()), true); err != nil {
			return Warning{}, errors.Join(fmt.Errorf("setting the mode of %s: %w", dst, err), fsys.Remove(part))
		}
		w.Private = w.Mode && closedToOthers(info.Mode())
		if err := stamped(&w, st.Chtimes(part, info.ModTime()), false); err != nil {
			return Warning{}, errors.Join(fmt.Errorf("setting the time of %s: %w", dst, err), fsys.Remove(part))
		}
		// The answer was of the part file, which is about to be dst.
		w.Err = renamed(w.Err, part, dst)
	}
	if err := fsys.Rename(part, dst); err != nil {
		return Warning{}, errors.Join(fmt.Errorf("writing %s: %w", dst, err), fsys.Remove(part))
	}
	return w, nil
}

// moving is the items a move moves in turn, and how they count. One the
// file system moves by a rename is one item, whatever it holds. Once a
// rename fails as one across volumes, the move copies and deletes, and
// what the items still to go hold is counted at once, so the totals stand
// from then on and the progress never falls back.
type moving struct {
	srcs []string
	// at is the item being moved, and items, bytes and removed the
	// progress as it started.
	at             int
	items, removed int
	bytes          int64
	// sizes holds what each item holds, for those counted.
	sizes []treeSize
}

// treeSize is what an item holds: itself and all under it.
type treeSize struct {
	items   int
	bytes   int64
	counted bool
}

// moves starts a move of srcs in turn, each one item until it is counted.
func (r *runner) moves(srcs []string) {
	r.moving = &moving{srcs: srcs, sizes: make([]treeSize, len(srcs))}
	r.p.itemsTotal = len(srcs)
	r.tell(true)
}

// begin notes that item i of the move starts.
func (r *runner) begin(i int) {
	m := r.moving
	m.at, m.items, m.bytes, m.removed = i, r.p.items, r.p.bytes, r.p.removed
}

// end counts the item the move is at as done. One that was counted is
// then done with all it held, whatever of it was skipped, merged or
// moved by a rename after all.
func (r *runner) end() {
	m := r.moving
	if size := m.sizes[m.at]; size.counted {
		items, bytes, removed := m.items+size.items, m.bytes+size.bytes, m.removed+size.items
		if r.p.items != items || r.p.bytes != bytes || r.p.removed != removed {
			r.p.leaps++
		}
		r.p.items, r.p.bytes, r.p.removed = items, bytes, removed
	} else {
		r.p.items++
	}
	r.tell(false)
}

// countAcross counts what src holds, as a move is to copy and delete it
// across volumes, and with it what the items the move has still to move
// hold, which are most likely across volumes too.
func (r *runner) countAcross(src string) error {
	m := r.moving
	if m == nil {
		// One item moved by itself.
		n, b, err := r.measure(src)
		r.p.itemsTotal += n
		r.p.bytesTotal += b
		r.p.removeTotal += n
		return err
	}
	if m.sizes[m.at].counted {
		return nil
	}
	return r.count(func() error {
		for i := m.at; i < len(m.srcs); i++ {
			if m.sizes[i].counted {
				continue
			}
			n, b, err := r.measure(m.srcs[i])
			switch {
			case err == nil:
			case i == m.at || r.ctx.Err() != nil:
				return err
			default:
				// One that cannot be read fails in its turn, not now.
				continue
			}
			m.sizes[i] = treeSize{items: n, bytes: b, counted: true}
			// It was one item until now.
			r.p.itemsTotal += n - 1
			r.p.bytesTotal += b
			r.p.removeTotal += n
		}
		return nil
	})
}

// moveAll moves srcs into dest.
func (r *runner) moveAll(srcs []string, dest string) error {
	r.moves(srcs)
	ps := r.env.fs.Paths()
	for i, src := range srcs {
		r.begin(i)
		dst := ps.Join(dest, ps.Base(src))
		if ps.Same(src, dst) {
			r.end()
			continue
		}
		if err := into(r.env.fs, src, dest); err != nil {
			return err
		}
		to, skip, merge, _, err := r.resolve(src, dst)
		if err != nil {
			return err
		}
		if !skip {
			if err := r.moveItem(src, to, merge, true); err != nil {
				return err
			}
			r.rec.landed = append(r.rec.landed, ps.Base(to))
		}
		r.end()
	}
	return nil
}

// moveItem moves src to dst, or into the folder there with merge, by a
// rename on one volume and by a copy and a delete across volumes. top
// records the move.
func (r *runner) moveItem(src, dst string, merge, top bool) error {
	if err := r.ctx.Err(); err != nil {
		return err
	}
	r.p.current = src
	if merge {
		_, err := r.mergeInto(src, dst)
		return err
	}
	_, statErr := r.env.fs.Lstat(dst)
	if statErr != nil && !errors.Is(statErr, fs.ErrNotExist) {
		return fmt.Errorf("moving %s: %w", src, statErr)
	}
	replacing := statErr == nil
	err := ErrCrossDevice
	if !r.env.across {
		err = r.env.fs.Rename(src, dst)
	}
	switch {
	case err == nil && replacing:
		r.rec.replaced++
	case err == nil:
	case !errors.Is(err, ErrCrossDevice):
		return fmt.Errorf("moving %s: %w", src, err)
	default:
		// A copy that replaces counts the file it replaced.
		if err := r.moveAcross(src, dst, replacing); err != nil {
			return err
		}
	}
	if top && !replacing {
		r.did(src, dst)
	}
	return nil
}

// mergeInto moves the contents of the folder src into the folder dst, and
// removes src once nothing in it was skipped, at any depth. kept reports
// that something was skipped, and src kept.
func (r *runner) mergeInto(src, dst string) (kept bool, err error) {
	kids, err := readDirSorted(r.ctx, r.env.fs, src)
	if err != nil {
		return false, fmt.Errorf("reading %s: %w", src, err)
	}
	ps := r.env.fs.Paths()
	for _, k := range kids {
		s, d := ps.Join(src, k.Name()), ps.Join(dst, k.Name())
		to, skip, m, _, err := r.resolve(s, d)
		if err != nil {
			return false, err
		}
		switch {
		case skip:
			kept = true
		case m:
			if err := r.ctx.Err(); err != nil {
				return false, err
			}
			r.p.current = s
			deep, err := r.mergeInto(s, to)
			if err != nil {
				return false, err
			}
			kept = kept || deep
		default:
			if err := r.moveItem(s, to, false, true); err != nil {
				return false, err
			}
		}
	}
	if kept {
		return true, nil
	}
	if err := r.env.fs.Remove(src); err != nil {
		return false, fmt.Errorf("removing %s after moving what it held: %w", src, err)
	}
	return false, nil
}

// moveAcross moves src to another volume by copying it and deleting it.
// A copy that fails is taken away again.
func (r *runner) moveAcross(src, dst string, replacing bool) error {
	if err := r.countAcross(src); err != nil {
		return err
	}
	info, err := r.lstat(src)
	if err != nil {
		return fmt.Errorf("reading %s: %w", src, err)
	}
	written := r.rec.written
	err = r.copyItem(src, dst, info, false, replacing, false)
	if err == nil {
		err = r.land()
	}
	if err != nil {
		// What is still on its way stops before anything is taken away.
		r.stop()
		if replacing || !realDir(info) {
			return err
		}
		// The cleanup runs even when the operation was cancelled. What
		// it takes away is no longer warned of, or counted as written.
		cerr := removeAll(context.WithoutCancel(r.ctx), r.env.fs, dst)
		r.unwarn(dst)
		if cerr == nil {
			r.rec.written = written
		}
		return errors.Join(err, cerr)
	}
	r.p.removing = true
	defer func() { r.p.removing = false }()
	if err := r.removeAs(src, realDir(info), &r.p.removed); err != nil {
		return err
	}
	return r.land()
}

// errTrashless says a file system has no trash.
var errTrashless = errors.New("this file system has no trash; delete permanently instead")

// errNotTrashable says the trash cannot take an item, as one on another
// volume than it, though it takes others. trashAll passes such an item
// by, and the window asks to delete it for good, so it is said only where
// that is certain: never of a failure that may pass.
var errNotTrashable = errors.New("it cannot go to the trash")

// cannotTrash is errNotTrashable, saying why in words a question about
// deleting the item can show.
type cannotTrash struct {
	why string
	err error
}

func (c cannotTrash) Error() string { return c.why }

func (c cannotTrash) Unwrap() error { return c.err }

// Is makes the error match errNotTrashable.
func (c cannotTrash) Is(target error) bool { return target == errNotTrashable }

// notTrashed says the trash could not take paths, for the reason err gives
// of the first, while it took the other items.
type notTrashed struct {
	paths []string
	err   error
}

func (e *notTrashed) Error() string { return e.err.Error() }

func (e *notTrashed) Unwrap() error { return e.err }

// trashAll moves srcs to the trash. An item the trash cannot take is
// passed by, and the others go; the error then names those left.
func (r *runner) trashAll(srcs []string) error {
	if r.env.trash == nil {
		return errTrashless
	}
	r.p.itemsTotal = len(srcs)
	r.tell(true)
	var left notTrashed
	for _, src := range srcs {
		if err := r.ctx.Err(); err != nil {
			return err
		}
		r.p.current = src
		r.tell(false)
		at := time.Now()
		to, err := r.env.trash.Trash(src)
		if errors.Is(err, errNotTrashable) {
			left.paths = append(left.paths, src)
			left.err = cmp.Or(left.err, err)
			continue
		}
		if err != nil {
			return err
		}
		r.rec.steps = append(r.rec.steps, step{from: src, to: to, at: at})
		r.p.items++
	}
	if len(left.paths) > 0 {
		return &left
	}
	return nil
}

// deleteAll deletes srcs for good.
func (r *runner) deleteAll(srcs []string) error {
	err := r.count(func() error {
		for _, s := range srcs {
			n, _, err := r.measure(s)
			if err != nil {
				return err
			}
			r.p.itemsTotal += n
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, s := range srcs {
		if err := r.removeTree(s, &r.p.items); err != nil {
			return err
		}
		r.did(s, "")
	}
	return r.land()
}

// removeTree deletes path and all it holds, the contents first, and
// counts each item it deletes in done.
func (r *runner) removeTree(path string, done *int) error {
	if err := r.ctx.Err(); err != nil {
		return err
	}
	info, err := r.lstat(path)
	if err != nil {
		return fmt.Errorf("deleting %s: %w", r.env.fs.Paths().Show(path), err)
	}
	return r.removeAs(path, realDir(info), done)
}

// removeAs is removeTree for path, a folder where dir is set. Files go
// alongside others where the file system is a Spreader, and each folder
// once what it held has gone, while the rest goes on.
func (r *runner) removeAs(path string, dir bool, done *int) error {
	if err := r.removeIn(path, dir, done, nil); err != nil {
		return err
	}
	for r.folders > 0 {
		if err := r.removeEmptied(done); err != nil {
			return err
		}
		if r.folders == 0 {
			break
		}
		if err := r.land(); err != nil {
			return err
		}
		if len(r.emptied) == 0 {
			return fmt.Errorf("deleting %s: %d folders were left waiting", r.env.fs.Paths().Show(path), r.folders)
		}
	}
	return nil
}

// goneDir is a folder being deleted: how many of its items are still
// there, and the folder it is in.
type goneDir struct {
	path string
	left int
	in   *goneDir
}

// gone counts one item of d as gone, and d as emptied once it holds no
// more.
func (r *runner) gone(d *goneDir) {
	if d == nil {
		return
	}
	d.left--
	if d.left == 0 {
		r.emptied = append(r.emptied, d)
	}
}

// removeIn starts deleting path, in the folder in. A folder is read and
// its items started on, and the folder itself is left for removeEmptied.
func (r *runner) removeIn(path string, dir bool, done *int, in *goneDir) error {
	if err := r.ctx.Err(); err != nil {
		return err
	}
	fsys := r.env.fs
	if !dir {
		r.p.current = path
		return r.flyRemove(path, done, in)
	}
	kids, err := r.readDir(path)
	if err != nil {
		return fmt.Errorf("reading %s: %w", fsys.Paths().Show(path), err)
	}
	d := &goneDir{path: path, left: len(kids), in: in}
	r.folders++
	if len(kids) == 0 {
		r.emptied = append(r.emptied, d)
	}
	for _, k := range kids {
		if err := r.removeIn(fsys.Paths().Join(path, k.Name()), k.IsDir(), done, d); err != nil {
			return err
		}
		if err := r.removeEmptied(done); err != nil {
			return err
		}
	}
	return nil
}

// removeEmptied starts removing the folders emptied so far.
func (r *runner) removeEmptied(done *int) error {
	for len(r.emptied) > 0 {
		d := r.emptied[0]
		r.emptied = r.emptied[1:]
		r.folders--
		r.p.current = d.path
		if err := r.flyRemove(d.path, done, d.in); err != nil {
			return err
		}
	}
	return nil
}

// flyRemove removes path, a file or an empty folder, and counts it gone
// from the folder in once it has.
func (r *runner) flyRemove(path string, done *int, in *goneDir) error {
	return r.fly(func(context.Context) error {
		if err := r.env.fs.Remove(path); err != nil {
			return fmt.Errorf("deleting %s: %w", r.env.fs.Paths().Show(path), err)
		}
		return nil
	}, func() {
		*done++
		r.gone(in)
		r.tell(false)
	})
}

// checkName says what is wrong with name as the name of an item in paths
// of style ps, or nothing.
func checkName(ps PathStyle, name string) error {
	switch {
	case strings.TrimSpace(name) == "":
		return errors.New("a name cannot be empty")
	case name == "." || name == "..":
		return fmt.Errorf("%q is not a name an item can have", name)
	case strings.ContainsAny(name, `/`+ps.Sep()):
		return fmt.Errorf("a name cannot hold %q", ps.Sep())
	case ps.windowsNames() && strings.ContainsAny(name, `<>:"|?*`):
		return errors.New(`a name cannot hold any of < > : " | ? *`)
	}
	return nil
}

// rename gives src a new name in its folder.
func (r *runner) rename(src, name string) error {
	fsys := r.env.fs
	ps := fsys.Paths()
	if err := checkName(ps, name); err != nil {
		return err
	}
	dst := ps.Join(ps.Dir(src), name)
	if dst == src {
		return nil
	}
	sInfo, err := fsys.Lstat(src)
	if err != nil {
		return fmt.Errorf("renaming %s: %w", ps.Show(src), err)
	}
	dInfo, err := fsys.Lstat(dst)
	switch {
	case err == nil && !sameFile(fsys, sInfo, dInfo):
		return fmt.Errorf("%s already exists", ps.Show(dst))
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("renaming %s: %w", ps.Show(src), err)
	}
	if err := fsys.Rename(src, dst); err != nil {
		return fmt.Errorf("renaming %s: %w", ps.Show(src), err)
	}
	r.did(src, dst)
	return nil
}

// newFolder makes a folder called name in dir.
func (r *runner) newFolder(dir, name string) error {
	ps := r.env.fs.Paths()
	if err := checkName(ps, name); err != nil {
		return err
	}
	path := ps.Join(dir, name)
	if err := r.env.fs.Mkdir(path, 0o777); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("%s already exists", ps.Show(path))
		}
		return fmt.Errorf("making %s: %w", ps.Show(path), err)
	}
	r.did("", path)
	return nil
}

// undo reverses what rec did, the last step first. Where it stops, it
// keeps the steps it did not undo in left.
func (r *runner) undo(rec *record) error {
	steps := slices.Clone(rec.steps)
	slices.Reverse(steps)
	// What a move moved goes back as it came, across volumes too.
	tos := make([]string, len(steps))
	for i, s := range steps {
		tos[i] = s.to
	}
	r.moves(tos)
	for i, s := range steps {
		r.begin(i)
		err := r.ctx.Err()
		if err == nil {
			r.p.current = s.to
			if rec.kind == OpTrash {
				r.p.current = s.from
			}
			r.tell(false)
			err = r.undoStep(rec.kind, s)
		}
		if err != nil {
			r.rec.left = slices.Clone(rec.steps[:len(steps)-i])
			return err
		}
		r.end()
	}
	return nil
}

// undoStep reverses one step of an operation of kind k.
func (r *runner) undoStep(k OpKind, s step) error {
	fsys := r.env.fs
	ps := fsys.Paths()
	switch k {
	case OpCopy, OpNewFolder, OpZip, OpExtract:
		if r.env.trash == nil {
			return errTrashless
		}
		to, err := r.env.trash.Trash(s.to)
		if err != nil {
			return err
		}
		r.did(s.to, to)
	case OpMove, OpRename:
		info, err := fsys.Lstat(s.from)
		switch {
		case err == nil && caseOnly(fsys, s, info):
			if err = fsys.Rename(s.to, s.from); err != nil {
				return fmt.Errorf("renaming %s back: %w", s.to, err)
			}
			r.did(s.to, s.from)
			return nil
		case err == nil:
			return fmt.Errorf("%s exists again, so %s cannot go back there", s.from, ps.Base(s.to))
		case !errors.Is(err, fs.ErrNotExist):
			return fmt.Errorf("moving %s back: %w", s.to, err)
		}
		// A move that merged a folder removed the folder it emptied.
		if err := mkdirAll(fsys, ps.Dir(s.from), 0o777); err != nil {
			return fmt.Errorf("moving %s back: %w", s.to, err)
		}
		if err := r.moveItem(s.to, s.from, false, true); err != nil {
			return err
		}
	case OpTrash:
		return r.restore(s)
	case OpDelete, OpUndo:
		return errors.New("this cannot be undone")
	}
	return nil
}

// caseOnly reports whether step s changed only the case of a name, on a
// file system that ignores case: from, found as info, is the item at to.
func caseOnly(fsys FS, s step, info fs.FileInfo) bool {
	ps := fsys.Paths()
	if !ps.Same(ps.Dir(s.from), ps.Dir(s.to)) || !strings.EqualFold(ps.Base(s.from), ps.Base(s.to)) {
		return false
	}
	now, err := fsys.Lstat(s.to)
	return err == nil && sameFile(fsys, info, now)
}

// undoable reports whether rec can be undone, on a file system with a
// trash when trash is set. Undoing a copy, a new folder, a zip or an
// extraction moves what it made to the trash.
func undoable(rec record, trash bool) bool {
	if !trash && (rec.kind == OpCopy || rec.kind == OpNewFolder || rec.kind == OpZip || rec.kind == OpExtract) {
		return false
	}
	return len(rec.steps) > 0 && rec.kind != OpDelete && rec.kind != OpUndo
}
