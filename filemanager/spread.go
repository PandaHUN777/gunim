package filemanager

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/marrasen/gunim/zipcrypt"
)

// Spreader is a file system on which every call waits on a round trip, as one over SFTP does. An operation on it
// keeps up to Spread small files going at once, and reads up to that many folders at once.
type Spreader interface {
	Spread() int
}

// smallFile is the size from which a file is copied on its own rather than alongside others.
const smallFile = 1 << 20

// spreadOf is how many small files an operation on fsys keeps going at once: one, unless it is a Spreader.
func spreadOf(fsys FS) int {
	if s, ok := optional[Spreader](fsys); ok {
		return max(s.Spread(), 1)
	}
	return 1
}

// flight is the small files an operation has going at once. Their work runs on goroutines of their own, and what
// each did is counted on the operation's goroutine once it has landed.
type flight struct {
	ctx    context.Context
	cancel context.CancelFunc
	n      int
	slots  chan struct{}
	wg     sync.WaitGroup

	mu     sync.Mutex
	landed []func()
	err    error

	// lists holds each folder's items as counting read them, sorted by name, and infos what counting found at the
	// top of each item, for the operation to use once rather than read again.
	lists map[string][]fs.DirEntry
	infos map[string]fs.FileInfo

	// claimed holds the paths the files on their way go to.
	claimed map[string]bool

	// taken holds the names, in lower case, in the folder takenIn that a copy of many items goes into, as read when
	// it started, and those it has used since.
	taken   map[string]bool
	takenIn string

	// stamps set the mode and the time of the folders a copy made, once what goes in them has landed.
	stamps []func() error
}

// newFlight returns a flight of n at once under ctx, or nil for one at a time.
func newFlight(ctx context.Context, n int) *flight {
	if n <= 1 {
		return nil
	}
	ctx, cancel := context.WithCancel(ctx)
	return &flight{
		ctx: ctx, cancel: cancel, n: n, slots: make(chan struct{}, n),
		lists: map[string][]fs.DirEntry{}, infos: map[string]fs.FileInfo{}, claimed: map[string]bool{},
	}
}

// fly runs work, and then, on the operation's goroutine once work has succeeded, then. Without a flight both run
// now.
func (r *runner) fly(work func(ctx context.Context) error, then func()) error {
	f := r.fl
	if f == nil {
		if err := work(r.ctx); err != nil {
			return err
		}
		then()
		return nil
	}
	if err := r.settle(); err != nil {
		return err
	}
	select {
	case f.slots <- struct{}{}:
	case <-f.ctx.Done():
		return r.settle()
	}
	f.wg.Add(1)
	go func() {
		defer f.wg.Done()
		err := work(f.ctx)
		<-f.slots
		f.mu.Lock()
		defer f.mu.Unlock()
		if err != nil {
			if f.err == nil {
				f.err = err
				f.cancel()
			}
			return
		}
		f.landed = append(f.landed, then)
	}()
	return nil
}

// settle counts the work that has landed, and returns the first failure of the work in flight.
func (r *runner) settle() error {
	f := r.fl
	if f == nil {
		return nil
	}
	f.mu.Lock()
	landed, err := f.landed, f.err
	f.landed = nil
	f.mu.Unlock()
	for _, then := range landed {
		then()
	}
	if err == nil {
		err = f.ctx.Err()
	}
	return err
}

// land waits for the work in flight, counts it, and then sets the folders' modes and times that waited for it.
func (r *runner) land() error {
	f := r.fl
	if f == nil {
		return nil
	}
	f.wg.Wait()
	if err := r.settle(); err != nil {
		return err
	}
	clear(f.claimed)
	stamps := f.stamps
	f.stamps = nil
	for _, stamp := range stamps {
		if err := stamp(); err != nil {
			return err
		}
	}
	return nil
}

// stop cancels the work in flight, waits for it, and counts what landed, for an operation that is over.
func (r *runner) stop() {
	if f := r.fl; f != nil {
		f.cancel()
		f.wg.Wait()
		_ = r.settle()
	}
}

// later runs stamp once what is in flight has landed, or now without a flight.
func (r *runner) later(stamp func() error) error {
	if r.fl == nil {
		return stamp()
	}
	r.fl.stamps = append(r.fl.stamps, stamp)
	return nil
}

// claim notes that a file on its way goes to dst, first letting the one already going there land.
func (r *runner) claim(dst string) error {
	f := r.fl
	if f == nil {
		return nil
	}
	key := strings.ToLower(dst)
	if f.claimed[key] {
		if err := r.land(); err != nil {
			return err
		}
	}
	f.claimed[key] = true
	return nil
}

// claimed reports whether a file on its way goes to dst.
func (r *runner) claimed(dst string) bool {
	return r.fl != nil && r.fl.claimed[strings.ToLower(dst)]
}

// lstat says what is at path, as counting found it where it did.
func (r *runner) lstat(path string) (fs.FileInfo, error) {
	if f := r.fl; f != nil {
		if info, ok := f.infos[path]; ok {
			delete(f.infos, path)
			return info, nil
		}
	}
	return r.env.fs.Lstat(path)
}

// readDir reads the items of the folder dir sorted by name, as counting read them where it did.
func (r *runner) readDir(dir string) ([]fs.DirEntry, error) {
	if f := r.fl; f != nil {
		if es, ok := f.lists[dir]; ok {
			delete(f.lists, dir)
			return es, nil
		}
	}
	return readDirSorted(r.ctx, r.env.fs, dir)
}

// measureSpread is measure on a flight: it reads the folders under path many at once, and keeps what it reads for
// the operation.
func (r *runner) measureSpread(path string) (items int, size int64, err error) {
	f, fsys := r.fl, r.env.fs
	info, err := fsys.Lstat(path)
	if err != nil {
		return 0, 0, fmt.Errorf("reading %s: %w", path, err)
	}
	f.infos[path] = info
	items = 1
	if info.Mode().IsRegular() {
		size = info.Size()
	}
	if !realDir(info) {
		return items, size, nil
	}

	ctx, cancel := context.WithCancel(r.ctx)
	defer cancel()
	ps := fsys.Paths()
	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		first error
		found atomic.Int64
		slots = make(chan struct{}, f.n)
	)
	failed := func(err error) {
		mu.Lock()
		defer mu.Unlock()
		if first == nil {
			first = err
			cancel()
		}
	}
	var list func(dir string)
	list = func(dir string) {
		defer wg.Done()
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			return
		}
		es, err := readDirSorted(ctx, fsys, dir)
		<-slots
		if err != nil {
			failed(fmt.Errorf("reading %s: %w", dir, err))
			return
		}
		var n int
		var b int64
		for _, e := range es {
			n++
			if e.Type().IsRegular() {
				info, err := e.Info()
				if err != nil {
					failed(fmt.Errorf("reading %s: %w", ps.Join(dir, e.Name()), err))
					return
				}
				b += info.Size()
			}
			if e.IsDir() {
				wg.Add(1)
				go list(ps.Join(dir, e.Name()))
			}
		}
		found.Add(int64(n))
		mu.Lock()
		defer mu.Unlock()
		f.lists[dir] = es
		items += n
		size += b
	}
	wg.Add(1)
	go list(path)

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	counted := r.p.counted
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
			if r.p.counting {
				r.p.counted = counted + 1 + int(found.Load())
				r.tell(false)
			}
			continue
		case <-done:
		}
		break
	}
	if r.p.counting {
		r.p.counted = counted + items
	}
	if first == nil {
		first = r.ctx.Err()
	}
	return items, size, first
}

// readTaken reads the names in dest once, so a copy of many items into it knows which are free without asking of
// each.
func (r *runner) readTaken(dest string) error {
	f := r.fl
	if f == nil {
		return nil
	}
	es, err := r.env.fs.ReadDir(r.ctx, dest)
	if err != nil {
		return fmt.Errorf("reading %s: %w", dest, err)
	}
	f.takenIn = dest
	f.taken = make(map[string]bool, len(es))
	for _, e := range es {
		f.taken[strings.ToLower(e.Name())] = true
	}
	return nil
}

// free reports whether nothing was at dst when the copy read the folder it goes in, and notes that something is
// now.
func (r *runner) free(dst string) bool {
	f := r.fl
	if f == nil || f.taken == nil {
		return false
	}
	ps := r.env.fs.Paths()
	name := strings.ToLower(ps.Base(dst))
	if !ps.Same(ps.Dir(dst), f.takenIn) || f.taken[name] {
		return false
	}
	f.taken[name] = true
	return true
}

// freeName is freeName on the runner's file system, passing by the paths files on their way go to.
func (r *runner) freeName(path string) (string, error) {
	if r.fl == nil {
		return freeName(r.env.fs, path)
	}
	ps := r.env.fs.Paths()
	dir, base := ps.Split(path)
	for n := 1; ; n++ {
		p := path
		if n > 1 {
			p = ps.Join(dir, numbered(base, n))
		}
		if r.claimed(p) {
			continue
		}
		_, err := r.env.fs.Lstat(p)
		if errors.Is(err, fs.ErrNotExist) {
			return p, nil
		}
		if err != nil {
			return "", err
		}
	}
}

// spreading gives r a flight where its file system is a Spreader and no limit holds its pace.
func (r *runner) spreading() *runner {
	if r.env.limit == 0 {
		r.fl = newFlight(r.ctx, spreadOf(r.env.fs))
	}
	return r
}

// treeItem is an item zipTreeAhead writes: where it is, and what it is.
type treeItem struct {
	path string
	info fs.FileInfo
}

// treeItems lists the item at root and all it holds, in the order walkTree visits them, leaving out the file at
// skip.
func (r *runner) treeItems(root, skip string) ([]treeItem, error) {
	ps := r.env.fs.Paths()
	info, err := r.lstat(root)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", ps.Show(root), err)
	}
	var items []treeItem
	var walk func(p string, info fs.FileInfo) error
	walk = func(p string, info fs.FileInfo) error {
		if err := r.ctx.Err(); err != nil {
			return err
		}
		if skip != "" && ps.Same(p, skip) {
			return nil
		}
		items = append(items, treeItem{path: p, info: info})
		if !info.IsDir() {
			return nil
		}
		es, err := r.readDir(p)
		if err != nil {
			return fmt.Errorf("reading %s: %w", ps.Show(p), err)
		}
		for _, e := range es {
			kid := ps.Join(p, e.Name())
			info, err := e.Info()
			if err != nil {
				return fmt.Errorf("reading %s: %w", ps.Show(kid), err)
			}
			if err := walk(kid, info); err != nil {
				return err
			}
		}
		return nil
	}
	return items, walk(root, info)
}

// zipTreeAhead is zipTree on a flight: it reads the small files ahead, many at once, and writes each into zw in
// its turn.
func (r *runner) zipTreeAhead(zw *zipcrypt.Writer, src, skip string) error {
	ps := r.env.fs.Paths()
	top := ps.Dir(src)
	items, err := r.treeItems(src, skip)
	if err != nil {
		return err
	}
	ahead, stop := r.readAhead(items)
	defer stop()
	for i, it := range items {
		rel, err := r.zipEntry(ps, top, it.path)
		if err != nil {
			return err
		}
		r.p.current = it.path
		var body io.Reader
		if a := ahead[i]; a != nil {
			var got fetched
			select {
			case got = <-a.c:
			case <-r.ctx.Done():
				return r.ctx.Err()
			}
			a.done()
			if got.err != nil {
				return fmt.Errorf("reading %s: %w", ps.Show(it.path), got.err)
			}
			body = bytes.NewReader(got.b)
		}
		if err := r.zipItem(zw, it.path, rel, it.info, body); err != nil {
			return err
		}
		r.p.items++
		r.tell(false)
	}
	return nil
}

// fetched is a file read ahead: what it holds, or why it could not be read.
type fetched struct {
	b   []byte
	err error
}

// ahead is a file being read ahead: what it holds comes on c, and done lets the next one be read.
type ahead struct {
	c    chan fetched
	done func()
}

// readAhead reads the small files among items ahead of the operation, up to its spread at once and no further
// ahead than that. It returns, for each item, where what it holds comes, or nil for one left to be read in its
// turn, and what stops the reading.
func (r *runner) readAhead(items []treeItem) (out []*ahead, stop func()) {
	ctx, cancel := context.WithCancel(r.ctx)
	slots := make(chan struct{}, r.fl.n)
	out = make([]*ahead, len(items))
	for i, it := range items {
		if it.info.Mode().IsRegular() && it.info.Size() < smallFile {
			out[i] = &ahead{c: make(chan fetched, 1), done: func() { <-slots }}
		}
	}
	fsys := r.env.fs
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i, a := range out {
			if a == nil {
				continue
			}
			select {
			case slots <- struct{}{}:
			case <-ctx.Done():
				return
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				b, err := r.readSmall(fsys, items[i].path, items[i].info.Size())
				a.c <- fetched{b: b, err: err}
			}()
		}
	}()
	return out, func() {
		cancel()
		wg.Wait()
	}
}

// readSmall reads the small file at path on fsys, of size bytes, which
// stops a little past its size where r.capped says.
func (r *runner) readSmall(fsys FS, path string, size int64) (b []byte, err error) {
	f, err := fsys.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() {
		if cerr := f.Close(); cerr != nil && err == nil {
			b, err = nil, cerr
		}
	}()
	return io.ReadAll(r.capped(f, path, size))
}

// bigWriter is out for a file of size bytes, or -1 where that is not known, on fsys. On a Spreader, a file of
// smallFile or more is written through out's own ReadFrom, which keeps many writes on their way at once where
// Write sends one after another. end ends the writing: with abort nil it waits for the last write and returns how
// the writing went, and with abort set it stops the writing and returns nil.
func bigWriter(fsys FS, out io.Writer, size int64) (w io.Writer, end func(abort error) error) {
	rf, ok := out.(io.ReaderFrom)
	if !ok || spreadOf(fsys) <= 1 || size >= 0 && size < smallFile {
		return out, func(error) error { return nil }
	}
	pr, pw := io.Pipe()
	done := make(chan error, 1)
	go func() {
		_, err := rf.ReadFrom(pr)
		// Writes after a failure fail with it, rather than wait.
		pr.CloseWithError(err)
		done <- err
	}()
	var once sync.Once
	return pw, func(abort error) (err error) {
		once.Do(func() {
			if abort != nil {
				pw.CloseWithError(abort)
				<-done
				return
			}
			_ = pw.Close()
			err = <-done
		})
		return err
	}
}
