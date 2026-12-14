package recorderclient

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The recordings folders (RECORDINGS_DIR, ADR 0002, "The recordings
// folders").
//
// The plugin's datagrams aren't authenticated: any local process can send
// the client a call_end, and its filename is a path the client reads,
// uploads and deletes. Found in a security review on 2026-12-14: a forged
// call_end could delete any file the client could, upload any readable WAV
// as a call, or name a FIFO or a device that hung or crashed the client at
// every start. So the client only reads or deletes a file that, with every
// symbolic link resolved, lies inside one of the recordings folders, and
// that is itself a regular file and not a link; it opens the file without
// following a link or blocking, checks the opened file's type, and reads at
// most MaxRecordingDuration of audio.

// MaxRecordingDuration is the longest recording the client reads: 15
// minutes, far longer than a trunked call. The read is capped at that much
// 16 kHz audio (maxWAVBytes, about 29 MB), so a huge file can't take the
// client's memory: the read holds the file and its samples, about 58 MB,
// inside the client's 128 MB budget (SPEC.md section 7). A longer
// recording is refused as unreadable and kept.
const MaxRecordingDuration = 15 * time.Minute

// maxWAVBytes is MaxRecordingDuration of 16-bit mono at the highest of
// SampleRates, plus room for the headers.
const maxWAVBytes = int64(MaxRecordingDuration/time.Second)*16000*2 + 64<<10

// Errors from the recordings folders' checks.
var (
	ErrOutsideRecordings = errors.New("not inside the recordings folders (RECORDINGS_DIR)")
	ErrNotRegular        = errors.New("not a regular file")
	ErrTooLong           = fmt.Errorf("longer than %s", MaxRecordingDuration)
)

// recordingDirs are the folders the client may read and delete recordings
// in. A folder's own symbolic links are resolved at each check, so one made
// or moved after the client starts still works. Empty refuses every file.
type recordingDirs []string

// newRecordingDirs cleans dirs, which must be absolute.
func newRecordingDirs(dirs []string) (recordingDirs, error) {
	var out recordingDirs
	for _, d := range dirs {
		if d == "" {
			continue
		}
		if !filepath.IsAbs(d) {
			return nil, fmt.Errorf("recordings folder %q isn't an absolute path", d)
		}
		out = append(out, filepath.Clean(d))
	}
	if len(out) == 0 {
		return nil, errors.New("no recordings folder (RECORDINGS_DIR) is set")
	}
	return out, nil
}

// missing returns the folders that aren't directories now.
func (d recordingDirs) missing() []string {
	var out []string
	for _, dir := range d {
		if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
			out = append(out, dir)
		}
	}
	return out
}

// within reports whether p, clean and absolute, is strictly below dir.
func within(dir, p string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// plausible is the check made on call_end's filename before it's queued,
// without touching the disk (the file is checked again when it's read): an
// absolute path, already clean, below one of the folders as written.
func (d recordingDirs) plausible(name string) error {
	if name == "" || !filepath.IsAbs(name) || filepath.Clean(name) != name {
		return ErrOutsideRecordings
	}
	for _, dir := range d {
		if within(dir, name) {
			return nil
		}
	}
	return ErrOutsideRecordings
}

// resolve checks name and returns its path with every link resolved: it
// must lie below one of the folders (each resolved too), and be a regular
// file, not itself a link. A missing file's error wraps os.ErrNotExist.
func (d recordingDirs) resolve(name string) (string, error) {
	if err := d.plausible(name); err != nil {
		return "", err
	}
	fi, err := os.Lstat(name)
	if err != nil {
		return "", err
	}
	if !fi.Mode().IsRegular() {
		return "", ErrNotRegular
	}
	real, err := filepath.EvalSymlinks(name)
	if err != nil {
		return "", err
	}
	for _, dir := range d {
		rd, err := filepath.EvalSymlinks(dir)
		if err != nil {
			continue
		}
		if within(rd, real) {
			return real, nil
		}
	}
	return "", ErrOutsideRecordings
}

// remove deletes the recording name, if it passes resolve.
func (d recordingDirs) remove(name string) error {
	real, err := d.resolve(name)
	if err != nil {
		return err
	}
	return os.Remove(real)
}

// read reads the recording name as the uploader does, if it passes
// resolve.
func (d recordingDirs) read(name string) (rate int, pcm []int16, err error) {
	real, err := d.resolve(name)
	if err != nil {
		return 0, nil, err
	}
	return ReadRecording(real)
}

// openRecording opens path for reading without following a final link or
// blocking on a FIFO, and checks that what it opened is a regular file.
func openRecording(path string) (*os.File, int64, error) {
	f, err := openNoFollow(path)
	if err != nil {
		return nil, 0, err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, 0, err
	}
	if !fi.Mode().IsRegular() {
		f.Close()
		return nil, 0, fmt.Errorf("%s: %w", path, ErrNotRegular)
	}
	return f, fi.Size(), nil
}

// readCapped reads all of r, failing with ErrTooLong past maxWAVBytes.
func readCapped(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxWAVBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > maxWAVBytes {
		return nil, ErrTooLong
	}
	return b, nil
}
