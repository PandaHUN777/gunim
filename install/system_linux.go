//go:build linux && !android

package install

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/png"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// Linux installs, paths count letter case, and a running program is
// replaced by moving another over it.
const (
	supported = true
	caseless  = false
	exeSuffix = ""
	// foldersHere is false: the file manager a folder opens with is the
	// desktop's to choose.
	foldersHere = false
)

// movesAside is false: a running program on Linux is replaced by moving
// another over it. A test sets it, to take Windows' way here.
var movesAside = false

// home is the user's home folder.
func home() (string, error) { return os.UserHomeDir() }

// dataHome is $XDG_DATA_HOME, or ~/.local/share, and configHome
// $XDG_CONFIG_HOME, or ~/.config.
func dataHome() (string, error) {
	if d := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(d) {
		return d, nil
	}
	h, err := home()
	return filepath.Join(h, ".local", "share"), err
}

func configHome() (string, error) {
	if d := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(d) {
		return d, nil
	}
	h, err := home()
	return filepath.Join(h, ".config"), err
}

// defaultDir is ~/.local/share/<ID>: the program and its files, with a
// link to the program in ~/.local/bin.
func defaultDir(a *App) (string, error) {
	d, err := dataHome()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, a.id()), nil
}

// places are where an install puts what it adds to the desktop.
type places struct {
	// link is the link in ~/.local/bin, app the desktop file, icon its
	// icon, autostart the desktop file that starts the program with the
	// session, desk the shortcut on the desktop, and mime the program's
	// own kinds of file.
	link, app, icon, autostart, desk, mime string
	// apps and mimes are the folders the desktop's databases cover.
	apps, mimes string
}

func placesFor(a *App) (places, error) {
	d, err := dataHome()
	if err != nil {
		return places{}, err
	}
	c, err := configHome()
	if err != nil {
		return places{}, err
	}
	h, err := home()
	if err != nil {
		return places{}, err
	}
	id := a.id()
	return places{
		link:      filepath.Join(h, ".local", "bin", a.exe()),
		app:       filepath.Join(d, "applications", id+".desktop"),
		icon:      filepath.Join(d, "icons", "hicolor", "256x256", "apps", id+".png"),
		autostart: filepath.Join(c, "autostart", id+".desktop"),
		desk:      filepath.Join(desktopDir(h), id+".desktop"),
		mime:      filepath.Join(d, "mime", "packages", id+".xml"),
		apps:      filepath.Join(d, "applications"),
		mimes:     filepath.Join(d, "mime"),
	}, nil
}

// desktopDir is the user's desktop folder, as user-dirs.dirs names it,
// or ~/Desktop.
func desktopDir(h string) string {
	c, err := configHome()
	if err == nil {
		raw, err := os.ReadFile(filepath.Join(c, "user-dirs.dirs"))
		if err == nil {
			for _, line := range strings.Split(string(raw), "\n") {
				v, ok := strings.CutPrefix(strings.TrimSpace(line), "XDG_DESKTOP_DIR=")
				if !ok {
					continue
				}
				v = strings.Trim(v, `"`)
				v = strings.Replace(v, "$HOME", h, 1)
				if filepath.IsAbs(v) {
					return v
				}
			}
		}
	}
	return filepath.Join(h, "Desktop")
}

// write writes data to path, making its folder.
func write(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return writeFile(path, data, mode)
}

// register adds the program to the desktop: the link in ~/.local/bin,
// the desktop file and its icon, the kinds of file it opens, and,
// as picked, the shortcut on the desktop and the start with the
// session. What was not picked is taken away, as after an install that
// had it.
func register(a *App, in Installation) error {
	p, err := placesFor(a)
	if err != nil {
		return err
	}
	if !samePath(filepath.Dir(p.link), in.Dir) {
		if err := link(p.link, in.Exe, func(to string) bool { return a.ours(in, to) }); err != nil {
			return fmt.Errorf("link %s: %w", p.link, err)
		}
	}
	icon := ""
	if a.Icon != nil {
		var b bytes.Buffer
		if err := png.Encode(&b, square(a.Icon, 256)); err != nil {
			return err
		}
		if err := write(p.icon, b.Bytes(), 0o644); err != nil {
			return fmt.Errorf("write the icon: %w", err)
		}
		icon = a.id()
	}
	var types []string
	var own []FileType
	for _, t := range a.FileTypes {
		if !in.Chose(FileTypeKey(t)) {
			continue
		}
		types = append(types, mimeOf(a, t))
		if t.MIME == "" {
			own = append(own, t)
		}
	}
	if len(own) > 0 {
		if err := write(p.mime, mimeXML(a, own), 0o644); err != nil {
			return fmt.Errorf("write the kinds of file: %w", err)
		}
	} else if ownTypes(a, p.mime) {
		_ = os.Remove(p.mime)
	}
	field := ""
	if len(types) > 0 {
		field = "%F"
	}
	if err := write(p.app, desktopFile(a, in.Exe, icon, nil, field, types), 0o644); err != nil {
		return fmt.Errorf("write the desktop file: %w", err)
	}
	if in.Chose(PickDesktop) {
		if fi, err := os.Stat(filepath.Dir(p.desk)); err == nil && fi.IsDir() {
			if err := write(p.desk, desktopFile(a, in.Exe, icon, nil, "", nil), 0o755); err != nil {
				return fmt.Errorf("put %s on the desktop: %w", a.Name, err)
			}
			// GNOME runs a desktop file on the desktop only once it is
			// marked trusted; without gio this is left for the user.
			if gio, err := exec.LookPath("gio"); err == nil {
				runTool(gio, "set", p.desk, "metadata::trusted", "true")
			}
		}
	} else if launches(a, in, p.desk) {
		_ = os.Remove(p.desk)
	}
	if a.Autostart != nil && in.Chose(PickAutostart) {
		if err := write(p.autostart, desktopFile(a, in.Exe, icon, a.Autostart.Args, "", nil), 0o644); err != nil {
			return fmt.Errorf("start %s with the session: %w", a.Name, err)
		}
	} else if launches(a, in, p.autostart) {
		_ = os.Remove(p.autostart)
	}
	if err := writeSchemes(a, in, p, icon); err != nil {
		return err
	}
	refresh(p)
	for _, t := range a.FileTypes {
		if t.Default && in.Chose(FileTypeKey(t)) {
			if xdg, err := exec.LookPath("xdg-mime"); err == nil {
				runTool(xdg, "default", a.id()+".desktop", mimeOf(a, t))
			}
		}
	}
	for _, sc := range a.Schemes {
		claimScheme(filepath.Base(schemeFile(a, p, sc.Name)), schemeMIME(sc.Name))
	}
	return nil
}

// schemeFile is the desktop file that opens links of scheme name: one
// of its own beside the program's, as it starts the program with the
// scheme's Args, and is not shown among the applications.
func schemeFile(a *App, p places, name string) string {
	return filepath.Join(p.apps, a.id()+"-"+name+"-link.desktop")
}

// schemeMIME is the media type the desktop knows links of scheme name
// by.
func schemeMIME(name string) string { return "x-scheme-handler/" + name }

// writeSchemes writes the desktop file of each of a's schemes, and
// takes away those of the program's no longer in a.Schemes.
func writeSchemes(a *App, in Installation, p places, icon string) error {
	want := map[string]bool{}
	for _, sc := range a.Schemes {
		f := schemeFile(a, p, sc.Name)
		want[f] = true
		file := desktopFile(a, in.Exe, icon, sc.Args, "%u", []string{schemeMIME(sc.Name)})
		file = append(file, "NoDisplay=true\n"...)
		if err := write(f, file, 0o644); err != nil {
			return fmt.Errorf("register %s: links: %w", sc.Name, err)
		}
	}
	var gone []string
	for _, f := range ownSchemeFiles(a, in, p) {
		if !want[f] {
			if err := os.Remove(f); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			gone = append(gone, filepath.Base(f))
		}
	}
	forgetDefaults(gone...)
	return nil
}

// ownSchemeFiles are the desktop files for links that start the
// program of install in.
func ownSchemeFiles(a *App, in Installation, p places) []string {
	found, _ := filepath.Glob(filepath.Join(p.apps, a.id()+"-*-link.desktop"))
	var out []string
	for _, f := range found {
		if launches(a, in, f) {
			out = append(out, f)
		}
	}
	return out
}

// claimScheme makes the desktop file desk the one that opens links of
// media type mime, through xdg-mime, or, without it, in the user's
// mimeapps.list as xdg-mime writes it: only while no program is, or
// desk is already, so a program the user picked since keeps them.
func claimScheme(desk, mime string) {
	xdg, err := exec.LookPath("xdg-mime")
	if err != nil {
		xdg = ""
	}
	c, err := configHome()
	if err != nil {
		return
	}
	path := filepath.Join(c, "mimeapps.list")
	raw, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return
	}
	// xdg-mime knows more places than mimeapps.list, but a query that
	// fails or says nothing falls back to the list.
	now := mimeDefault(string(raw), mime)
	if xdg != "" {
		if out, ok := toolOutput(xdg, "query", "default", mime); ok && strings.TrimSpace(out) != "" {
			now = strings.TrimSpace(out)
		}
	}
	if now != "" && now != desk {
		return
	}
	if xdg != "" {
		runTool(xdg, "default", desk, mime)
		return
	}
	_ = writeConfig(path, []byte(setMimeDefault(string(raw), mime, desk)))
}

// mimeDefault is the first desktop file the [Default Applications]
// group of the mimeapps.list list names for mime, or "".
func mimeDefault(list, mime string) string {
	group := false
	for _, line := range strings.Split(list, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "[") {
			group = t == "[Default Applications]"
			continue
		}
		key, value, ok := strings.Cut(t, "=")
		if !group || !ok || strings.TrimSpace(key) != mime {
			continue
		}
		for _, e := range strings.Split(value, ";") {
			if e = strings.TrimSpace(e); e != "" {
				return e
			}
		}
	}
	return ""
}

// writeConfig writes data to the user's settings file at path: where
// path is a link, as to a folder of the user's settings kept apart, to
// the file it leads to, and with the mode that file has.
func writeConfig(path string, data []byte) error {
	mode := os.FileMode(0o644)
	if to, err := filepath.EvalSymlinks(path); err == nil {
		path = to
		if fi, err := os.Stat(to); err == nil {
			mode = fi.Mode().Perm()
		}
	}
	return write(path, data, mode)
}

// setMimeDefault is the mimeapps.list list with desk the default for
// mime, in its [Default Applications] group, made where it is missing.
func setMimeDefault(list, mime, desk string) string {
	lines := strings.Split(strings.TrimRight(list, "\n"), "\n")
	if list == "" {
		lines = nil
	}
	group, at := false, -1
	for i, line := range lines {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "[") {
			if group {
				break
			}
			group = t == "[Default Applications]"
			if group {
				at = i + 1
			}
			continue
		}
		if !group {
			continue
		}
		at = i + 1
		if key, _, ok := strings.Cut(t, "="); ok && strings.TrimSpace(key) == mime {
			lines[i] = mime + "=" + desk + ";"
			return strings.Join(lines, "\n") + "\n"
		}
	}
	entry := mime + "=" + desk + ";"
	if at < 0 {
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, "[Default Applications]", entry)
	} else {
		lines = append(lines[:at], append([]string{entry}, lines[at:]...)...)
	}
	return strings.Join(lines, "\n") + "\n"
}

// detect reads what an install that kept no record of itself has on
// the desktop: the shortcut on the desktop and the start with the
// session.
func detect(a *App, _ string) map[string]bool {
	out := map[string]bool{}
	p, err := placesFor(a)
	if err != nil {
		return out
	}
	there := func(f string) bool { _, err := os.Stat(f); return err == nil }
	if !a.NoDesktop {
		out[PickDesktop] = there(p.desk)
	}
	if a.Autostart != nil {
		out[PickAutostart] = there(p.autostart)
	}
	return out
}

// unregister takes away all that register adds. A desktop file of the
// same name that starts another program stays, and with it the icon,
// the kinds of file and the defaults of that name.
func unregister(a *App, in Installation) error {
	p, err := placesFor(a)
	if err != nil {
		return err
	}
	var drop []string
	for _, f := range []string{p.autostart, p.desk} {
		if launches(a, in, f) {
			drop = append(drop, f)
		}
	}
	var links []string
	for _, f := range ownSchemeFiles(a, in, p) {
		drop = append(drop, f)
		links = append(links, filepath.Base(f))
	}
	app := launches(a, in, p.app)
	if app {
		drop = append(drop, p.app, p.icon)
		if ownTypes(a, p.mime) {
			drop = append(drop, p.mime)
		}
	}
	for _, f := range drop {
		if err := os.Remove(f); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	// The link, only while it is the program's: a file of that name
	// put there by something else stays.
	if to, err := os.Readlink(p.link); err == nil && a.ours(in, linkTarget(p.link, to)) {
		_ = os.Remove(p.link)
	}
	if app {
		links = append(links, a.id()+".desktop")
	}
	forgetDefaults(links...)
	refresh(p)
	return nil
}

// launches reports whether the desktop file at path starts the program
// of install in.
func launches(a *App, in Installation, path string) bool {
	raw, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "Exec="); ok {
			exe := execProgram(v)
			if !filepath.IsAbs(exe) {
				if found, err := exec.LookPath(exe); err == nil {
					exe = found
				}
			}
			return exe != "" && a.ours(in, exe)
		}
	}
	return false
}

// execProgram is the program an Exec line's value starts: its first
// argument, its escapes undone, as execArg writes them.
func execProgram(v string) string {
	v = strings.ReplaceAll(strings.TrimSpace(v), `\\`, `\`)
	if !strings.HasPrefix(v, `"`) {
		first, _, _ := strings.Cut(v, " ")
		return strings.ReplaceAll(first, "%%", "%")
	}
	var b strings.Builder
	for i := 1; i < len(v); i++ {
		switch c := v[i]; c {
		case '"':
			return strings.ReplaceAll(b.String(), "%%", "%")
		case '\\':
			if i+1 < len(v) {
				i++
				b.WriteByte(v[i])
			}
		default:
			b.WriteByte(c)
		}
	}
	return ""
}

// ownTypes reports whether the file at path teaches the desktop the
// program's own kinds of file, as mimeXML writes it.
func ownTypes(a *App, path string) bool {
	raw, err := os.ReadFile(path)
	return err == nil && strings.Contains(string(raw), `type="application/x-`+a.id()+`-`)
}

// linkTarget is to, the target of the link at at, as a full path.
func linkTarget(at, to string) string {
	if filepath.IsAbs(to) {
		return to
	}
	return filepath.Join(filepath.Dir(at), to)
}

// forgetDefaults takes the desktop files desks out of the user's
// mimeapps.list, where xdg-mime named them the ones to open kinds of
// file or links, so nothing is left pointing at a program that is gone.
func forgetDefaults(desks ...string) {
	if len(desks) == 0 {
		return
	}
	c, err := configHome()
	if err != nil {
		return
	}
	path := filepath.Join(c, "mimeapps.list")
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var out []string
	changed := false
	for _, line := range strings.Split(string(raw), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if !ok || strings.HasPrefix(strings.TrimSpace(line), "[") {
			out = append(out, line)
			continue
		}
		var keep []string
		dropped := false
		for _, e := range strings.Split(value, ";") {
			switch e = strings.TrimSpace(e); {
			case slices.Contains(desks, e):
				dropped = true
			case e != "":
				keep = append(keep, e)
			}
		}
		if !dropped {
			out = append(out, line)
			continue
		}
		changed = true
		if len(keep) > 0 {
			out = append(out, key+"="+strings.Join(keep, ";")+";")
		}
	}
	if changed {
		_ = writeConfig(path, []byte(strings.Join(out, "\n")))
	}
}

// refresh has the desktop read its databases of applications and kinds
// of file again, where it has the tools.
func refresh(p places) {
	if tool, err := exec.LookPath("update-mime-database"); err == nil {
		if _, err := os.Stat(filepath.Join(p.mimes, "packages")); err == nil {
			runTool(tool, p.mimes)
		}
	}
	if tool, err := exec.LookPath("update-desktop-database"); err == nil {
		runTool(tool, p.apps)
	}
}

// link makes at a link to exe, in place of one there before that ours
// says is the program, or leads to it. A file or a link at that place
// that is another program's is left, and said.
func link(at, exe string, ours func(string) bool) error {
	if fi, err := os.Lstat(at); err == nil {
		if fi.Mode()&os.ModeSymlink == 0 {
			if !ours(at) {
				return fmt.Errorf("%s is a file of its own", at)
			}
		} else if to, err := os.Readlink(at); err != nil {
			return err
		} else if to = linkTarget(at, to); !ours(to) && !ours(at) {
			return fmt.Errorf("%s leads to %s, another program", at, to)
		}
		if err := os.Remove(at); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		return err
	}
	return os.Symlink(exe, at)
}

// mimeOf is t's media type: as the application gave it, or the
// program's own.
func mimeOf(a *App, t FileType) string {
	if t.MIME != "" {
		return t.MIME
	}
	return "application/x-" + a.id() + "-" + strings.ToLower(strings.TrimPrefix(t.Exts[0], "."))
}

// mimeXML teaches the desktop the program's own kinds of file.
func mimeXML(a *App, types []FileType) []byte {
	var b strings.Builder
	b.WriteString("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n")
	b.WriteString("<mime-info xmlns=\"http://www.freedesktop.org/standards/shared-mime-info\">\n")
	for _, t := range types {
		fmt.Fprintf(&b, "  <mime-type type=%q>\n", mimeOf(a, t))
		name := t.Name
		if name == "" {
			name = a.Name + " file"
		}
		fmt.Fprintf(&b, "    <comment>%s</comment>\n", xmlText(name))
		for _, e := range t.Exts {
			fmt.Fprintf(&b, "    <glob pattern=\"*%s\"/>\n", xmlText(strings.ToLower(e)))
		}
		b.WriteString("  </mime-type>\n")
	}
	b.WriteString("</mime-info>\n")
	return []byte(b.String())
}

// xmlText is s with the characters XML gives a meaning escaped.
func xmlText(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}

// desktopFile is a desktop file for the program at exe, started with
// args and then field, the Exec line's field code, as "%F", or none
// when empty, opening the kinds of file or links types.
func desktopFile(a *App, exe, icon string, args []string, field string, types []string) []byte {
	var b strings.Builder
	b.WriteString("[Desktop Entry]\nType=Application\n")
	b.WriteString("Name=" + oneLine(a.Name) + "\n")
	if a.Description != "" {
		b.WriteString("Comment=" + oneLine(a.Description) + "\n")
	}
	b.WriteString("Exec=" + execArg(exe))
	for _, arg := range args {
		b.WriteString(" " + execArg(arg))
	}
	if field != "" {
		b.WriteString(" " + field)
	}
	b.WriteString("\n")
	if icon != "" {
		b.WriteString("Icon=" + icon + "\n")
	}
	b.WriteString("Terminal=false\n")
	cats := a.Categories
	if cats == "" {
		cats = "Utility;"
	}
	b.WriteString("Categories=" + oneLine(cats) + "\n")
	if len(types) > 0 {
		b.WriteString("MimeType=" + strings.Join(types, ";") + ";\n")
	}
	if a.Version != "" {
		b.WriteString("X-Gunim-Version=" + oneLine(a.Version) + "\n")
	}
	return []byte(b.String())
}

// oneLine is s as a desktop file's value: on one line, its backslashes
// escaped.
func oneLine(s string) string {
	return strings.NewReplacer("\\", `\\`, "\n", " ", "\r", " ", "\t", " ").Replace(s)
}

// execArg is an argument as an Exec line holds it: quoted when it has a
// space or a character the line gives a meaning, with the escapes the
// desktop entry spec asks for inside quotes, and its backslashes doubled
// again as a desktop file's strings have them.
func execArg(arg string) string {
	if arg != "" && !strings.ContainsAny(arg, " \t\n\"'\\><~|&;$*?#()`%") {
		return arg
	}
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range arg {
		switch r {
		case '"', '`', '$':
			b.WriteString(`\\`)
		case '\\':
			b.WriteString(`\\\`)
		case '%':
			b.WriteByte('%')
		}
		b.WriteRune(r)
	}
	b.WriteByte('"')
	return b.String()
}

// removeFiles takes the files away, and the folders under dir and dir
// itself that leaves empty. A running program on Linux can be taken
// away under itself.
func removeFiles(files []string, dir string) error {
	for _, f := range files {
		if err := os.Remove(f); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	pruneEmpty(dir)
	_ = os.Remove(dir)
	return nil
}

// removeWhenEnded takes the file at path away. A running program on
// Linux can be taken away under itself.
func removeWhenEnded(path string) { _ = os.Remove(path) }

// freeSpace is how many bytes the user may write to the file system
// dir is on.
func freeSpace(dir string) (int64, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return 0, err
	}
	// Bsize is int64 on amd64 and arm64 but int32 or uint32 elsewhere,
	// so the conversion is only unneeded on the machine the linter ran
	// on.
	return int64(st.Bavail) * int64(st.Bsize), nil //nolint:unconvert
}

// watchProcess watches the process pid: alive reports whether it still
// runs, and done lets it go. A process is known by when it started too,
// so another given its number once it has ended is not taken for it.
func watchProcess(pid int) (alive func() bool, done func()) {
	start, ok := procStart(pid)
	if !ok {
		return func() bool { return false }, func() {}
	}
	return func() bool {
		now, ok := procStart(pid)
		return ok && now == start
	}, func() {}
}

// procStart is when the process pid started, in the system's ticks, and
// false when it has ended, or has and waits for its parent to hear it.
func procStart(pid int) (string, bool) {
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return "", false
	}
	// The fields follow the program's name, in brackets that the name
	// may itself hold: the state first, and the start time twentieth.
	s := string(raw)
	at := strings.LastIndexByte(s, ')')
	if at < 0 {
		return "", false
	}
	f := strings.Fields(s[at+1:])
	if len(f) < 20 || f[0] == "Z" || f[0] == "X" {
		return "", false
	}
	return f[19], true
}

// procDir is where the kernel lists the processes.
const procDir = "/proc"

// running lists the processes running the program at exe.
func running(exe string) ([]int, error) {
	procs, err := runningParents(exe)
	if err != nil {
		return nil, err
	}
	pids := make([]int, 0, len(procs))
	for pid := range procs {
		pids = append(pids, pid)
	}
	return pids, nil
}

// runningParents lists the processes running the program at exe, each
// with the process that started it.
func runningParents(exe string) (map[int]int, error) {
	want := resolve(exe)
	entries, err := os.ReadDir(procDir)
	if err != nil {
		return nil, err
	}
	procs := map[int]int{}
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		to, err := os.Readlink(filepath.Join(procDir, e.Name(), "exe"))
		if err != nil {
			continue
		}
		// A program replaced while it runs reads as deleted.
		to = strings.TrimSuffix(to, " (deleted)")
		if to == want {
			procs[pid] = parentOf(pid)
		}
	}
	return procs, nil
}

// parentOf is the process that started pid, from /proc/<pid>/stat, whose
// fourth field it is, after the command's name in brackets, which may
// itself hold spaces and brackets.
func parentOf(pid int) int {
	raw, err := os.ReadFile(filepath.Join(procDir, strconv.Itoa(pid), "stat"))
	if err != nil {
		return 0
	}
	s := string(raw)
	i := strings.LastIndexByte(s, ')')
	if i < 0 {
		return 0
	}
	f := strings.Fields(s[i+1:])
	if len(f) < 2 {
		return 0
	}
	ppid, _ := strconv.Atoi(f[1])
	return ppid
}

// toolWait is how long one of the desktop's own tools is given before
// it is given up on. They are housekeeping — a mime database caught
// up, an icon marked trusted — and a hung one must not hold the
// installer.
const toolWait = 10 * time.Second

// runTool runs one of those tools and says nothing about how it went.
// Whether the desktop takes the hint is its own business.
func runTool(name string, args ...string) {
	ctx, cancel := context.WithTimeout(context.Background(), toolWait)
	defer cancel()
	_ = exec.CommandContext(ctx, name, args...).Run()
}

// toolOutput runs one of those tools and is what it printed, and
// false when it failed.
func toolOutput(name string, args ...string) (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), toolWait)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).Output()
	return string(out), err == nil
}

// launch starts the program at exe with args, on its own, with env
// added to this program's environment.
func launch(exe string, args []string, env ...string) error {
	// No context: the program started here outlives this one, which is
	// the whole point of starting it this way.
	cmd := exec.Command(exe, args...) //nolint:noctx
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
