//go:build !js

package vst3

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/marrasen/gunim/audio/plug"
)

// A Library is the VST3 plugins a host has on disk, which package plug
// finds by their IDs, as [PlugID] gives them, once the host hands
// [Library.Find] to [plug.AddFinder]: a song naming a VST3 plugin loads
// it as the song's plugins are looked up.
//
// A plugin that crashes as it loads takes the host down with it. So
// before the library loads a module, it writes the module's path to a
// journal, a small file, and clears it after. A path still written as
// the next library starts is a module that crashed: the library skips
// it from then on, lists it in [Library.Failed], and loads it again only
// when [Library.Retry] asks.
//
// A cache file beside the journal keeps the classes of each module of a
// bundle that lists nothing, by the size and time of its binary, so the
// next library lists them without loading the module.
// [Library.ClearCache] has every such module loaded again.
type Library struct {
	journal string
	// cache is the file of the classes of the unlisted modules.
	cache   string
	scanned chan struct{}
	// bundles is what the scan found, set before scanned closes.
	bundles []Bundle

	mu sync.Mutex
	// found are the plugins found; failed holds the errors of IDs that
	// would not load; crashed are the modules that crashed as they
	// loaded.
	found   []Found
	failed  map[string]error
	crashed []string
	// made is what the modules of the bundles that list nothing make, as
	// their loads found it.
	made scanCache
	// err stops the library: reading or writing its journal or cache
	// failed.
	err error
	// loading serializes the loads and the cache's writes.
	loading sync.Mutex
}

// Found is an effect or an instrument a Library found.
type Found struct {
	// ID is what package plug knows it by.
	ID string
	Class
	// Path is the bundle or file that makes it.
	Path string
}

// journalFile is what a library's journal holds.
type journalFile struct {
	// Loading is the module being loaded, or empty.
	Loading string
	// Crashed are the modules that crashed as they loaded.
	Crashed []string
}

// scanCache is what a library's cache file holds: the modules of the
// bundles that list nothing, by path.
type scanCache map[string]scannedModule

// scannedModule is what a module of a bundle that lists nothing made,
// and the size and time of its binary as it was loaded: a binary of
// another size or time is loaded again.
type scannedModule struct {
	Size, ModTime int64
	Classes       []Class
}

// stamp returns the size and time of the binary of the module at path.
func stamp(path string) (size, modTime int64, err error) {
	bin, err := binaryPath(path)
	if err != nil {
		return 0, 0, err
	}
	fi, err := os.Stat(bin)
	if err != nil {
		return 0, 0, err
	}
	return fi.Size(), fi.ModTime().UnixNano(), nil
}

// ErrCrashed is the error of a plugin whose module crashed as it loaded,
// as a library's journal tells.
var ErrCrashed = errors.New("vst3: the plugin's module crashed as it loaded, the last time it was tried")

// Journal returns where a program's library keeps its journal, by
// default: in the user's cache folder, named for the program.
func Journal() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	name := "program"
	if exe, err := os.Executable(); err == nil {
		name = strings.TrimSuffix(filepath.Base(exe), filepath.Ext(exe))
	}
	return filepath.Join(dir, "gunim", "vst3", name+".json")
}

// NewLibrary returns the library of the plugins in the system's folders,
// as [Dirs] gives them, and in dirs, scanned on a goroutine of its own:
// from what each bundle lists, or, for one that lists nothing, loading
// its module. It keeps its journal where [Journal] says.
func NewLibrary(dirs ...string) *Library { return NewLibraryAt(Journal(), dirs...) }

// NewLibraryAt is NewLibrary, keeping its journal in the file journal;
// an empty journal keeps none. A journal or cache it can't read or write
// stops the library, as [Library.JournalErr] reports.
func NewLibraryAt(journal string, dirs ...string) *Library {
	l := &Library{journal: journal, cache: cachePath(journal), scanned: make(chan struct{}), failed: map[string]error{}}
	var j journalFile
	err := readJSON(l.journal, &j)
	if err == nil {
		err = readJSON(l.cache, &l.made)
	}
	if l.made == nil {
		l.made = scanCache{}
	}
	if err == nil {
		if j.Loading != "" && !slices.Contains(j.Crashed, j.Loading) {
			j.Crashed = append(j.Crashed, j.Loading)
		}
		j.Loading = ""
		l.crashed = j.Crashed
		err = l.save(l.journal, j)
	}
	if err != nil {
		l.err = err
		close(l.scanned)
		return l
	}
	go l.scan(append(systemDirs(), dirs...))
	return l
}

// cachePath returns the path of the cache file beside journal.
func cachePath(journal string) string {
	if journal == "" {
		return ""
	}
	ext := filepath.Ext(journal)
	return strings.TrimSuffix(journal, ext) + "-scanned" + ext
}

// systemDirs gives the system's folders a library scans: [Dirs], or a
// test's own.
var systemDirs = Dirs

// readJSON reads the JSON file at path into v, leaving v as it is where
// path is empty or there is no file.
func readJSON(path string, v any) error {
	if path == "" {
		return nil
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err == nil {
		err = json.Unmarshal(b, v)
	}
	if err != nil {
		return fmt.Errorf("vst3: couldn't read %s: %w", path, err)
	}
	return nil
}

// writeJSON writes v to the file at path, whole and then renamed over
// it, so a crash leaves the old or the new.
func writeJSON(path string, v any) error {
	b, err := json.Marshal(v)
	if err == nil {
		err = os.MkdirAll(filepath.Dir(path), 0o755)
	}
	if err == nil {
		err = os.WriteFile(path+".tmp", b, 0o644)
	}
	if err == nil {
		err = os.Rename(path+".tmp", path)
	}
	if err != nil {
		return fmt.Errorf("vst3: couldn't write %s: %w", path, err)
	}
	return nil
}

// save writes v to the file at path, unless path is empty, and stops the
// library where that fails.
func (l *Library) save(path string, v any) error {
	if path == "" {
		return nil
	}
	err := writeJSON(path, v)
	if err != nil {
		l.mu.Lock()
		if l.err == nil {
			l.err = err
		}
		l.mu.Unlock()
	}
	return err
}

// saveCache writes the classes of the unlisted modules to the cache.
func (l *Library) saveCache() error {
	l.loading.Lock()
	defer l.loading.Unlock()
	l.mu.Lock()
	c := maps.Clone(l.made)
	l.mu.Unlock()
	return l.save(l.cache, c)
}

// JournalErr returns why the library stopped, as reading or writing its
// journal or cache failed, or nil.
func (l *Library) JournalErr() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.err
}

// beforeLoad, set by a test, runs as a module is about to load.
var beforeLoad func(path string)

// load runs fn, which loads the module at path, with the path in the
// journal while it runs, or returns ErrCrashed where it crashed before.
func (l *Library) load(path string, fn func() error) error {
	l.loading.Lock()
	defer l.loading.Unlock()
	l.mu.Lock()
	broken := l.err
	crashed := slices.Contains(l.crashed, path)
	j := journalFile{Loading: path, Crashed: slices.Clone(l.crashed)}
	l.mu.Unlock()
	if broken != nil {
		return broken
	}
	if crashed {
		return fmt.Errorf("%w: %s", ErrCrashed, path)
	}
	if err := l.save(l.journal, j); err != nil {
		return err
	}
	if beforeLoad != nil {
		beforeLoad(path)
	}
	err := fn()
	l.mu.Lock()
	j = journalFile{Crashed: slices.Clone(l.crashed)}
	l.mu.Unlock()
	if werr := l.save(l.journal, j); werr != nil {
		return werr
	}
	return err
}

// unlistedClasses returns the classes the module at path makes: from the
// cache where its binary is unchanged and it didn't crash, or else by
// loading it.
func (l *Library) unlistedClasses(path string) ([]Class, error) {
	// A binary that can't be read isn't cached, and Load reports why.
	size, modTime, stampErr := stamp(path)
	l.mu.Lock()
	s, ok := l.made[path]
	crashed := slices.Contains(l.crashed, path)
	l.mu.Unlock()
	if stampErr == nil && ok && !crashed && s.Size == size && s.ModTime == modTime {
		return slices.Clone(s.Classes), nil
	}
	var cs []Class
	err := l.load(path, func() error {
		m, err := Load(path)
		if err != nil {
			return err
		}
		cs = append(m.Effects(), m.Instruments()...)
		if stampErr == nil {
			l.remember(path, size, modTime, cs)
		}
		return nil
	})
	return cs, err
}

// remember keeps what the module at path made, for the cache.
func (l *Library) remember(path string, size, modTime int64, classes []Class) {
	l.mu.Lock()
	l.made[path] = scannedModule{Size: size, ModTime: modTime, Classes: slices.Clone(classes)}
	l.mu.Unlock()
}

func (l *Library) scan(dirs []string) {
	defer close(l.scanned)
	l.bundles = Scan(dirs...)
	var found []Found
	unlisted := map[string]bool{}
	for _, b := range l.bundles {
		classes := append(slices.Clone(b.Effects), b.Instruments...)
		if !b.Listed {
			unlisted[b.Path] = true
			cs, err := l.unlistedClasses(b.Path)
			if l.JournalErr() != nil {
				return
			}
			if err != nil {
				continue
			}
			classes = cs
		}
		for _, c := range classes {
			found = append(found, Found{ID: PlugID(c), Class: c, Path: b.Path})
		}
	}
	l.mu.Lock()
	l.found = append(l.found, found...)
	sortFound(l.found)
	// Drop the modules no longer on disk, or that list their classes now
	maps.DeleteFunc(l.made, func(path string, _ scannedModule) bool { return !unlisted[path] })
	l.mu.Unlock()
	_ = l.saveCache() // a failure stops the library, as JournalErr reports
}

// sortFound sorts fs by vendor, then name.
func sortFound(fs []Found) {
	slices.SortFunc(fs, func(a, b Found) int {
		if c := strings.Compare(strings.ToLower(a.Vendor), strings.ToLower(b.Vendor)); c != 0 {
			return c
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
}

// Scanned reports whether the scan is done, without waiting for it.
func (l *Library) Scanned() bool {
	select {
	case <-l.scanned:
		return true
	default:
		return false
	}
}

// Plugins returns the effects and instruments found, by vendor, then
// name, once the scan is done.
func (l *Library) Plugins() []Found {
	<-l.scanned
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.found)
}

// Failed returns the modules that crashed as they loaded, which the
// library loads no more until Retry asks, once the scan is done.
func (l *Library) Failed() []string {
	<-l.scanned
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.crashed)
}

// Retry loads the module at path again, one that crashed before, and
// lists the plugins it makes; should it crash again, the next library
// lists it as failed again. It returns why it would not load, as other
// than a crash.
func (l *Library) Retry(path string) error {
	<-l.scanned
	l.mu.Lock()
	l.crashed = slices.DeleteFunc(l.crashed, func(p string) bool { return p == path })
	for id, err := range l.failed {
		if errors.Is(err, ErrCrashed) {
			delete(l.failed, id)
		}
	}
	l.mu.Unlock()
	unlisted := slices.ContainsFunc(l.bundles, func(b Bundle) bool { return b.Path == path && !b.Listed })
	var cs []Class
	var err error
	if unlisted {
		cs, err = l.unlistedClasses(path)
	} else {
		err = l.load(path, func() error {
			m, err := Load(path)
			if err != nil {
				return err
			}
			cs = append(m.Effects(), m.Instruments()...)
			return nil
		})
	}
	if err != nil {
		return err
	}
	l.mu.Lock()
	for _, c := range cs {
		if !slices.ContainsFunc(l.found, func(f Found) bool { return f.ID == PlugID(c) }) {
			l.found = append(l.found, Found{ID: PlugID(c), Class: c, Path: path})
		}
	}
	sortFound(l.found)
	l.mu.Unlock()
	if unlisted {
		return l.saveCache()
	}
	return nil
}

// ClearCache empties the cache, so the next library loads every module of
// a bundle that lists nothing again, once the scan is done.
func (l *Library) ClearCache() error {
	<-l.scanned
	l.mu.Lock()
	clear(l.made)
	l.mu.Unlock()
	return l.saveCache()
}

// Find is a [plug.Finder]: it registers the plugin of id, a VST3
// plugin's ID found, and reports whether it did, once the scan is done.
// An ID it found nothing of, or whose plugin would not load, it
// remembers, with [Library.Err] saying why.
func (l *Library) Find(id string) bool {
	if _, ok := ClassID(id); !ok {
		return false
	}
	<-l.scanned
	l.mu.Lock()
	_, failed := l.failed[id]
	i := slices.IndexFunc(l.found, func(f Found) bool { return f.ID == id })
	var f Found
	if i >= 0 {
		f = l.found[i]
	}
	l.mu.Unlock()
	if failed {
		return false
	}
	err := fmt.Errorf("%w: %s", ErrNotFound, id)
	if i >= 0 {
		err = l.load(f.Path, func() error {
			m, err := Load(f.Path)
			if err != nil {
				return err
			}
			_, err = m.Register(f.Class)
			return err
		})
	}
	if err != nil {
		l.mu.Lock()
		l.failed[id] = err
		l.mu.Unlock()
		return false
	}
	return true
}

// Err returns why the plugin of ID id would not load, or nil.
func (l *Library) Err(id string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.failed[id]
}

var _ plug.Finder = (*Library)(nil).Find
