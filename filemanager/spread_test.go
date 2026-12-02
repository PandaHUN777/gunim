package filemanager

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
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
	"testing"
	"time"

	"github.com/marrasen/gunim/input"
)

// slowFS is the computer's own files with every call waiting delay first, as a server's do, and a Spreader of
// spread.
type slowFS struct {
	FS
	delay  time.Duration
	spread int
	// failOpen, where set, is the name of a file Open fails, and failReadFrom has a file's ReadFrom fail part way.
	failOpen     string
	failReadFrom bool

	mu        sync.Mutex
	on, most  int
	readFroms int
	// removing counts the Removes waiting now, and mostRemoving the most that waited at once.
	removing, mostRemoving int
}

func newSlowFS(delay time.Duration) *slowFS {
	return &slowFS{FS: LocalFS(), delay: delay, spread: 16}
}

// wait waits as a round trip does, and counts how many calls wait at once.
func (s *slowFS) wait() {
	s.mu.Lock()
	s.on++
	s.most = max(s.most, s.on)
	s.mu.Unlock()
	time.Sleep(s.delay)
	s.mu.Lock()
	s.on--
	s.mu.Unlock()
}

// mostAtOnce is the most calls that waited at once.
func (s *slowFS) mostAtOnce() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.most
}

func (s *slowFS) ID() string  { return "slow" }
func (s *slowFS) Spread() int { return s.spread }

func (s *slowFS) ReadDir(ctx context.Context, dir string) ([]fs.DirEntry, error) {
	s.wait()
	return s.FS.ReadDir(ctx, dir)
}

func (s *slowFS) Stat(path string) (fs.FileInfo, error) {
	s.wait()
	return s.FS.Stat(path)
}

func (s *slowFS) Lstat(path string) (fs.FileInfo, error) {
	s.wait()
	return s.FS.Lstat(path)
}

func (s *slowFS) Open(path string) (io.ReadSeekCloser, error) {
	s.wait()
	if s.failOpen != "" && filepath.Base(path) == s.failOpen {
		return nil, errors.New("the server went away")
	}
	return s.FS.Open(path)
}

func (s *slowFS) Create(path string) (io.WriteCloser, error) {
	s.wait()
	w, err := s.FS.Create(path)
	if err != nil {
		return nil, err
	}
	return slowFile{WriteCloser: w, s: s}, nil
}

// slowFile is a file slowFS writes, whose ReadFrom it counts.
type slowFile struct {
	io.WriteCloser
	s *slowFS
}

func (f slowFile) ReadFrom(r io.Reader) (int64, error) {
	f.s.mu.Lock()
	f.s.readFroms++
	f.s.mu.Unlock()
	if f.s.failReadFrom {
		n, _ := io.CopyN(f.WriteCloser, r, 1000)
		return n, errors.New("the server stopped taking writes")
	}
	return io.Copy(struct{ io.Writer }{f.WriteCloser}, r)
}

func (s *slowFS) Mkdir(path string, perm fs.FileMode) error {
	s.wait()
	return s.FS.Mkdir(path, perm)
}

func (s *slowFS) Rename(from, to string) error {
	s.wait()
	return s.FS.Rename(from, to)
}

func (s *slowFS) Remove(path string) error {
	s.mu.Lock()
	s.removing++
	s.mostRemoving = max(s.mostRemoving, s.removing)
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.removing--
		s.mu.Unlock()
	}()
	s.wait()
	return s.FS.Remove(path)
}

func (s *slowFS) Chmod(path string, mode fs.FileMode) error {
	s.wait()
	return os.Chmod(path, mode)
}

func (s *slowFS) Chtimes(path string, mod time.Time) error {
	s.wait()
	return os.Chtimes(path, time.Time{}, mod)
}

func (s *slowFS) Readlink(path string) (string, error) { s.wait(); return os.Readlink(path) }
func (s *slowFS) Symlink(target, path string) error    { s.wait(); return os.Symlink(target, path) }
func (s *slowFS) EvalSymlinks(path string) (string, error) {
	return filepath.EvalSymlinks(path)
}

// manyFiles makes n small files under root/src, in four folders with a folder in each, and returns their paths
// under src, written with slashes.
func manyFiles(t *testing.T, root string, n int) []string {
	t.Helper()
	rels := make([]string, 0, n)
	for i := range n {
		rels = append(rels, fmt.Sprintf("d%d/in/f%d.txt", i%4, i))
	}
	spec := make([]string, 0, 1+len(rels))
	spec = append(spec, "dst/")
	for _, rel := range rels {
		spec = append(spec, "src/"+rel)
	}
	tree(t, root, spec...)
	return rels
}

// slowEnv is testEnv on f.
func slowEnv(root string, f FS, ans answer, asked *int) env {
	e := testEnv(root, ans, asked)
	e.fs = f
	return e
}

// A copy on a Spreader keeps many small files going at once, and copies every one with its time, and each folder
// with its own.
func TestACopyOnASpreaderKeepsManyFilesGoing(t *testing.T) {
	root := t.TempDir()
	rels := manyFiles(t, root, 64)
	when := time.Date(2020, 5, 6, 7, 8, 9, 0, time.UTC)
	for _, p := range []string{"src/d1/in/f5.txt", "src/d1/in", "src/d1"} {
		if err := os.Chtimes(at(root, p), when, when); err != nil {
			t.Fatal(err)
		}
	}
	slow := newSlowFS(5 * time.Millisecond)
	var last progress
	e := slowEnv(root, slow, answer{}, nil)
	e.report = func(p progress) { last = p }
	srcs := []string{at(root, "src/d0"), at(root, "src/d1"), at(root, "src/d2"), at(root, "src/d3")}
	rec, err := runJob(context.Background(), job{kind: OpCopy, dest: at(root, "dst"), srcs: srcs}, e)
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range rels {
		if got := contents(t, at(root, "dst/"+rel)); got != "src/"+rel {
			t.Fatalf("%s holds %q", rel, got)
		}
	}
	for _, p := range []string{"dst/d1/in/f5.txt", "dst/d1/in", "dst/d1"} {
		info, err := os.Stat(at(root, p))
		if err != nil {
			t.Fatal(err)
		}
		if !info.ModTime().Equal(when) {
			t.Fatalf("%s was modified at %v, want %v", p, info.ModTime(), when)
		}
	}
	if slow.mostAtOnce() < 8 {
		t.Fatalf("at most %d calls were on their way at once", slow.mostAtOnce())
	}
	if rec.written != len(rels) || len(rec.steps) != 4 {
		t.Fatalf("the record says %d written and %d steps, want %d and 4", rec.written, len(rec.steps), len(rels))
	}
	if last.items != last.itemsTotal || last.bytes != last.bytesTotal || last.items != 4+4+len(rels) {
		t.Fatalf("the last progress was %+v, want all %d items and every byte", last, 4+4+len(rels))
	}
	parts, _ := filepath.Glob(at(root, "dst/*/in/*.part"))
	if len(parts) != 0 {
		t.Fatalf("left behind: %v", parts)
	}
}

// Many files copied into their own folder on a Spreader each take a name of their own.
func TestManyFilesCopiedIntoTheirOwnFolderTakeNamesOfTheirOwn(t *testing.T) {
	root := t.TempDir()
	srcs := make([]string, 0, 20)
	for i := range 20 {
		name := fmt.Sprintf("f%d.txt", i)
		tree(t, root, name)
		srcs = append(srcs, filepath.Join(root, name))
	}
	tree(t, root, "f3 (2).txt")
	_, err := runJob(context.Background(), job{kind: OpCopy, dest: root, srcs: srcs},
		slowEnv(root, newSlowFS(time.Millisecond), answer{}, nil))
	if err != nil {
		t.Fatal(err)
	}
	if got := len(names(t, root)); got != 41 {
		t.Fatalf("the folder holds %d items, want 41", got)
	}
	if got := contents(t, filepath.Join(root, "f3 (3).txt")); got != "f3.txt" {
		t.Fatalf("f3 (3).txt holds %q", got)
	}
}

// A copy of many items on a Spreader asks about each one already there, one at a time, and leaves the others free.
func TestACopyOnASpreaderAsksAboutEachClash(t *testing.T) {
	root := t.TempDir()
	srcs := make([]string, 0, 20)
	for i := range 20 {
		name := fmt.Sprintf("f%d.txt", i)
		tree(t, root, "src/"+name)
		srcs = append(srcs, at(root, "src/"+name))
	}
	tree(t, root, "dst/")
	for _, i := range []int{2, 7, 11} {
		if err := os.WriteFile(at(root, fmt.Sprintf("dst/f%d.txt", i)), []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	asked := 0
	_, err := runJob(context.Background(), job{kind: OpCopy, dest: at(root, "dst"), srcs: srcs},
		slowEnv(root, newSlowFS(time.Millisecond), answer{choice: choiceSkip}, &asked))
	if err != nil {
		t.Fatal(err)
	}
	if asked != 3 {
		t.Fatalf("it asked %d times, want 3", asked)
	}
	for i := range 20 {
		want := fmt.Sprintf("src/f%d.txt", i)
		if i == 2 || i == 7 || i == 11 {
			want = "old"
		}
		if got := contents(t, at(root, fmt.Sprintf("dst/f%d.txt", i))); got != want {
			t.Fatalf("f%d.txt holds %q, want %q", i, got, want)
		}
	}
}

// A delete on a Spreader takes every item away, and counts each.
func TestADeleteOnASpreaderRemovesEverything(t *testing.T) {
	root := t.TempDir()
	rels := manyFiles(t, root, 40)
	tree(t, root, "keep.txt", "one.txt")
	slow := newSlowFS(2 * time.Millisecond)
	var last progress
	e := slowEnv(root, slow, answer{}, nil)
	e.report = func(p progress) { last = p }
	_, err := runJob(context.Background(), job{kind: OpDelete, srcs: []string{at(root, "src"), at(root, "one.txt")}}, e)
	if err != nil {
		t.Fatal(err)
	}
	if got := names(t, root); !slices.Equal(got, []string{"dst", "keep.txt"}) {
		t.Fatalf("after the delete the folder holds %v", got)
	}
	want := 1 + 4 + 4 + len(rels) + 1
	if last.items != want || last.itemsTotal != want {
		t.Fatalf("the last progress was %+v, want %d of %d items", last, want, want)
	}
	if slow.mostAtOnce() < 8 {
		t.Fatalf("at most %d calls were on their way at once", slow.mostAtOnce())
	}
}

// A delete on a Spreader removes the files of many folders at once, and each folder once it is empty.
func TestADeleteOnASpreaderRemovesManyFoldersAtOnce(t *testing.T) {
	root := t.TempDir()
	spec := make([]string, 0, 64)
	for i := range 32 {
		spec = append(spec, fmt.Sprintf("src/d%02d/in/", i), fmt.Sprintf("src/d%02d/f.txt", i))
	}
	tree(t, root, spec...)
	slow := newSlowFS(5 * time.Millisecond)
	var last progress
	e := slowEnv(root, slow, answer{}, nil)
	e.report = func(p progress) { last = p }
	if _, err := runJob(context.Background(), job{kind: OpDelete, srcs: []string{at(root, "src")}}, e); err != nil {
		t.Fatal(err)
	}
	if got := names(t, root); len(got) != 0 {
		t.Fatalf("after the delete the folder holds %v", got)
	}
	if want := 1 + 32*3; last.items != want || last.itemsTotal != want {
		t.Fatalf("the last progress was %+v, want %d of %d items", last, want, want)
	}
	slow.mu.Lock()
	most := slow.mostRemoving
	slow.mu.Unlock()
	if most < 8 {
		t.Fatalf("at most %d removes were on their way at once", most)
	}
}

// A move across volumes on a Spreader copies everything, and then takes the originals away.
func TestAMoveAcrossVolumesOnASpreader(t *testing.T) {
	root := t.TempDir()
	rels := manyFiles(t, root, 24)
	e := slowEnv(root, newSlowFS(time.Millisecond), answer{}, nil)
	e.across = true
	_, err := runJob(context.Background(), job{kind: OpMove, dest: at(root, "dst"), srcs: []string{at(root, "src/d0"), at(root, "src/d1")}}, e)
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range rels {
		if !strings.HasPrefix(rel, "d0/") && !strings.HasPrefix(rel, "d1/") {
			continue
		}
		if got := contents(t, at(root, "dst/"+rel)); got != "src/"+rel {
			t.Fatalf("%s holds %q", rel, got)
		}
	}
	if got := names(t, at(root, "src")); !slices.Equal(got, []string{"d2", "d3"}) {
		t.Fatalf("after the move src holds %v", got)
	}
}

// One file that fails on a Spreader stops the copy, says which, and leaves no part file.
func TestOneFailureOnASpreaderStopsTheCopy(t *testing.T) {
	root := t.TempDir()
	manyFiles(t, root, 40)
	slow := newSlowFS(2 * time.Millisecond)
	slow.failOpen = "f9.txt"
	_, err := runJob(context.Background(), job{kind: OpCopy, dest: at(root, "dst"), srcs: []string{at(root, "src")}},
		slowEnv(root, slow, answer{}, nil))
	if err == nil || !strings.Contains(err.Error(), "f9.txt") {
		t.Fatalf("err = %v, want one naming f9.txt", err)
	}
	var parts []string
	_ = filepath.WalkDir(at(root, "dst"), func(p string, _ fs.DirEntry, err error) error {
		if err == nil && strings.HasSuffix(p, ".part") {
			parts = append(parts, p)
		}
		return err
	})
	if len(parts) != 0 {
		t.Fatalf("left behind: %v", parts)
	}
}

// A copy on a Spreader cancelled part way stops, and leaves no part file.
func TestACancelledCopyOnASpreaderLeavesNoPartFile(t *testing.T) {
	root := t.TempDir()
	manyFiles(t, root, 64)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e := slowEnv(root, newSlowFS(5*time.Millisecond), answer{}, nil)
	e.reportEvery = time.Nanosecond
	e.report = func(p progress) {
		if p.items > 10 {
			cancel()
		}
	}
	_, err := runJob(ctx, job{kind: OpCopy, dest: at(root, "dst"), srcs: []string{at(root, "src")}}, e)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	var parts []string
	_ = filepath.WalkDir(at(root, "dst"), func(p string, _ fs.DirEntry, err error) error {
		if err == nil && strings.HasSuffix(p, ".part") {
			parts = append(parts, p)
		}
		return err
	})
	if len(parts) != 0 {
		t.Fatalf("left behind: %v", parts)
	}
}

// zipNames lists the entries of the zip at path, in their order, each with what it holds.
func zipNames(t *testing.T, path string) []string {
	t.Helper()
	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = zr.Close() }()
	out := make([]string, 0, len(zr.File))
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, f.Name+"="+string(b))
	}
	return out
}

// A zip made on a Spreader reads its small files ahead many at once, and holds the same items, in the same order,
// as one made a file at a time.
func TestAZipOnASpreaderReadsAhead(t *testing.T) {
	root := t.TempDir()
	manyFiles(t, root, 64)
	if err := os.WriteFile(at(root, "src/d0/big.bin"), bytes.Repeat([]byte("b"), 2*smallFile), 0o644); err != nil {
		t.Fatal(err)
	}
	tree(t, root, "one/", "two/")
	if err := ZipFiles(context.Background(), LocalFS(), []string{at(root, "src")}, LocalFS(), at(root, "one"), "out.zip", "", nil); err != nil {
		t.Fatal(err)
	}
	slow := newSlowFS(2 * time.Millisecond)
	if err := ZipFiles(context.Background(), slow, []string{at(root, "src")}, slow, at(root, "two"), "out.zip", "", nil); err != nil {
		t.Fatal(err)
	}
	want, got := zipNames(t, at(root, "one/out.zip")), zipNames(t, at(root, "two/out.zip"))
	if !slices.Equal(got, want) {
		t.Fatalf("the zip holds %d entries, unlike the %d made a file at a time", len(got), len(want))
	}
	if slow.mostAtOnce() < 8 {
		t.Fatalf("at most %d calls were on their way at once", slow.mostAtOnce())
	}
}

// An archive extracted on a Spreader writes its small files many at once, and makes its links once they are in
// place.
func TestAnArchiveOnASpreaderExtractsWhole(t *testing.T) {
	root := t.TempDir()
	src := at(root, "src.tar.gz")
	f, err := os.Create(src)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	mod := time.Date(2024, 5, 6, 7, 8, 9, 0, time.UTC)
	add := func(h tar.Header, body string) {
		h.Size, h.ModTime = int64(len(body)), mod
		if err := tw.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 40 {
		add(tar.Header{Name: fmt.Sprintf("d%d/f%d.txt", i%4, i), Typeflag: tar.TypeReg, Mode: 0o644}, fmt.Sprint("file ", i))
	}
	add(tar.Header{Name: "d0/again.txt", Typeflag: tar.TypeLink, Linkname: "d1/f9.txt"}, "")
	for _, c := range []io.Closer{tw, gz, f} {
		if err := c.Close(); err != nil {
			t.Fatal(err)
		}
	}
	slow := newSlowFS(2 * time.Millisecond)
	_, err = runJob(context.Background(), job{kind: OpExtract, srcs: []string{src}, dest: root, name: "out"}, env{fs: slow})
	if err != nil {
		t.Fatal(err)
	}
	for i := range 40 {
		p := at(root, fmt.Sprintf("out/d%d/f%d.txt", i%4, i))
		if got := contents(t, p); got != fmt.Sprint("file ", i) {
			t.Fatalf("f%d.txt holds %q", i, got)
		}
		if info, err := os.Stat(p); err != nil || !info.ModTime().Equal(mod) {
			t.Fatalf("f%d.txt is %v, %v, want its time from the archive", i, info, err)
		}
	}
	if got := contents(t, at(root, "out/d0/again.txt")); got != "file 9" {
		t.Fatalf("the hard link holds %q", got)
	}
	if slow.mostAtOnce() < 8 {
		t.Fatalf("at most %d calls were on their way at once", slow.mostAtOnce())
	}
}

// Files uploaded to a Spreader go many at once, and one already there is asked about.
func TestUploadsToASpreaderGoManyAtOnce(t *testing.T) {
	root := t.TempDir()
	tree(t, root, "dst/f3.txt")
	streams := make([]*input.Stream, 0, 30)
	for i := range 30 {
		body := fmt.Sprint("file ", i)
		streams = append(streams, input.NewStream(fmt.Sprintf("f%d.txt", i), "", int64(len(body)), io.NopCloser(strings.NewReader(body))))
	}
	slow := newSlowFS(2 * time.Millisecond)
	asked := 0
	r := (&runner{ctx: context.Background(), env: slowEnv(root, slow, answer{choice: choiceSkip}, &asked)}).spreading()
	landed, _, _, err := r.uploadAll(streams, at(root, "dst"))
	r.stop()
	if err != nil {
		t.Fatal(err)
	}
	if asked != 1 || len(landed) != 29 {
		t.Fatalf("asked %d times and landed %d, want 1 and 29", asked, len(landed))
	}
	for i := range 30 {
		want := fmt.Sprint("file ", i)
		if i == 3 {
			want = "dst/f3.txt"
		}
		if got := contents(t, at(root, fmt.Sprintf("dst/f%d.txt", i))); got != want {
			t.Fatalf("f%d.txt holds %q, want %q", i, got, want)
		}
	}
	if slow.mostAtOnce() < 8 {
		t.Fatalf("at most %d calls were on their way at once", slow.mostAtOnce())
	}
}

// A big file copied on a Spreader goes through the file's own ReadFrom, whole.
func TestABigFileOnASpreaderGoesThroughReadFrom(t *testing.T) {
	root := t.TempDir()
	tree(t, root, "dst/")
	body := bytes.Repeat([]byte("0123456789abcdef"), 3*smallFile/16)
	if err := os.WriteFile(at(root, "big.bin"), body, 0o644); err != nil {
		t.Fatal(err)
	}
	slow := newSlowFS(time.Millisecond)
	var last progress
	e := slowEnv(root, slow, answer{}, nil)
	e.report = func(p progress) { last = p }
	if _, err := runJob(context.Background(), job{kind: OpCopy, dest: at(root, "dst"), srcs: []string{at(root, "big.bin")}}, e); err != nil {
		t.Fatal(err)
	}
	if got := contents(t, at(root, "dst/big.bin")); got != string(body) {
		t.Fatalf("the copy holds %d bytes, want %d", len(got), len(body))
	}
	if slow.readFroms != 1 {
		t.Fatalf("ReadFrom wrote %d files, want 1", slow.readFroms)
	}
	if last.bytes != int64(len(body)) {
		t.Fatalf("the progress says %d bytes, want %d", last.bytes, len(body))
	}
}

// A big file whose writing fails on a Spreader stops the copy, says so, and leaves no part file.
func TestABigFileThatFailsOnASpreaderLeavesNoPartFile(t *testing.T) {
	root := t.TempDir()
	tree(t, root, "dst/")
	if err := os.WriteFile(at(root, "big.bin"), make([]byte, 3*smallFile), 0o644); err != nil {
		t.Fatal(err)
	}
	slow := newSlowFS(time.Millisecond)
	slow.failReadFrom = true
	_, err := runJob(context.Background(), job{kind: OpCopy, dest: at(root, "dst"), srcs: []string{at(root, "big.bin")}},
		slowEnv(root, slow, answer{}, nil))
	if err == nil || !strings.Contains(err.Error(), "stopped taking writes") {
		t.Fatalf("err = %v, want the server's", err)
	}
	if got := names(t, at(root, "dst")); len(got) != 0 {
		t.Fatalf("the failed copy left %v", got)
	}
}

// A small file, and one on a file system that is no Spreader, are written as they were.
func TestBigWriterLeavesTheRestAlone(t *testing.T) {
	var b bytes.Buffer
	for _, c := range []struct {
		fsys FS
		size int64
	}{
		{newSlowFS(0), 10},
		{LocalFS(), 3 * smallFile},
	} {
		w, end := bigWriter(c.fsys, &b, c.size)
		if w != io.Writer(&b) || end(nil) != nil {
			t.Fatalf("a file of %d bytes on %T is written through something else", c.size, c.fsys)
		}
	}
}
