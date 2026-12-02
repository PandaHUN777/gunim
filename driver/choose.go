package driver

import (
	"errors"

	"github.com/marrasen/gunim/input"
)

// ChooseOptions describes a dialog for choosing files or folders to open.
type ChooseOptions struct {
	Title string
	// Folders chooses folders instead of files.
	Folders bool
	// Multiple lets more than one be chosen.
	Multiple bool
	// Folder is the folder the dialog opens in. Empty, or a folder that
	// is not there, leaves that to the system. [gunim.Client.ChooseFiles]
	// makes a relative one whole first.
	Folder string
	// Filters narrow the files shown, the first chosen to begin with.
	// None shows every file.
	Filters []FileFilter
}

// FileFilter is one choice of files to show, such as "Logs" for
// "*.log" and "*.jsonl".
type FileFilter struct {
	Name     string
	Patterns []string
}

// A FileChooser is a [Window] that can show the system's dialog for
// choosing files or folders to open, owned by the window. ChooseFiles
// blocks until the dialog closes, and returns nothing when it was
// cancelled. It may be called from any goroutine but the main one.
type FileChooser interface {
	ChooseFiles(o ChooseOptions) ([]string, error)
}

// A StreamChooser is a [Window] that shows the same dialog, and hands over
// the files chosen to read as they come, with no copies made. A file that
// failed to open is there too, and fails at its first Read.
type StreamChooser interface {
	ChooseStreams(o ChooseOptions) ([]*input.Stream, error)
}

// ErrNoChooser is returned where the platform has no file dialog gunim
// can show.
var ErrNoChooser = errors.New("driver: no file dialog on this platform")

// ErrNoGesture is returned where the system shows its file dialog only as
// the user clicks or types, as a browser does, and the user has done
// neither for a while. The program shows a button that asks again.
var ErrNoGesture = errors.New("driver: the browser shows its file dialog only as the user clicks or types")

// ErrNoDialog is returned where the system will show no file dialog for
// this program at all, as a browser for a page in a frame of another site.
// The error holds the system's words.
var ErrNoDialog = errors.New("driver: the system shows no file dialog here")

// SaveOptions describes a dialog for choosing where to save a file.
type SaveOptions struct {
	Title string
	// Name is the file name the dialog starts with.
	Name string
	// Folder is the folder the dialog opens in, as the folder of the
	// file being saved again under another name. Empty, or a folder
	// that is not there, leaves that to the system.
	// [gunim.Client.SaveFile] makes a relative one whole first.
	Folder string
	// Filters offer kinds of file to save as, the first chosen to begin
	// with. None offers every file.
	Filters []FileFilter
	// Untrusted says the file comes from a place not trusted, as a
	// download from the internet does. On Windows the file saved is
	// marked so, as a browser marks a download, and SmartScreen and
	// Office warn before they run or edit it. Elsewhere it changes
	// nothing.
	Untrusted bool
}

// A FileSaver is a [Window] that can show the system's dialog for choosing
// where to save a file, owned by the window. SaveFile blocks until the
// dialog closes, and returns "" when it was cancelled. The dialog asks
// before it lets an existing file be chosen. It may be called from any
// goroutine but the main one.
type FileSaver interface {
	SaveFile(o SaveOptions) (string, error)
}
