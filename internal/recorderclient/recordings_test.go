//go:build unix

package recorderclient

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	rp "github.com/RIKIKU/RadioArchive/internal/recorderproto"
)

// The recordings folders (recordings.go): from a security review on
// 2026-12-14, the client reads and deletes only regular files inside
// RECORDINGS_DIR, whatever a call_end's filename says.

// layout is a recordings folder with a WAV in it, and a file outside it
// that a forged call_end might name.
type layout struct {
	dirs    recordingDirs
	media   string
	wav     string // inside
	victim  string // outside
	outside string
}

func newLayout(t *testing.T) layout {
	t.Helper()
	root := t.TempDir()
	l := layout{media: filepath.Join(root, "media"), outside: filepath.Join(root, "elsewhere")}
	for _, d := range []string{l.media, l.outside} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	l.wav = writeWAV(t, l.media, "call.wav")
	l.victim = writeWAV(t, l.outside, "victim.wav")
	var err error
	if l.dirs, err = newRecordingDirs([]string{l.media}); err != nil {
		t.Fatal(err)
	}
	return l
}

func TestRecordingDirsRefuseWhatIsntARecording(t *testing.T) {
	l := newLayout(t)
	// A link inside the folder to the file outside, and a folder link.
	if err := os.Symlink(l.victim, filepath.Join(l.media, "link.wav")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(l.outside, filepath.Join(l.media, "sub")); err != nil {
		t.Fatal(err)
	}
	fifo := filepath.Join(l.media, "fifo.wav")
	if err := syscall.Mkfifo(fifo, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(l.media, "dir.wav"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		want error
	}{
		{l.victim, ErrOutsideRecordings},
		{"relative/call.wav", ErrOutsideRecordings},
		{"", ErrOutsideRecordings},
		{l.media, ErrOutsideRecordings},
		{l.media + "/../elsewhere/victim.wav", ErrOutsideRecordings},
		{"/etc/passwd", ErrOutsideRecordings},
		{"/dev/zero", ErrOutsideRecordings},
		{filepath.Join(l.media, "link.wav"), ErrNotRegular},
		{filepath.Join(l.media, "sub", "victim.wav"), ErrOutsideRecordings},
		{fifo, ErrNotRegular},
		{filepath.Join(l.media, "dir.wav"), ErrNotRegular},
		{filepath.Join(l.media, "gone.wav"), os.ErrNotExist},
	} {
		if err := l.dirs.remove(c.name); !errors.Is(err, c.want) {
			t.Errorf("remove(%q) = %v, want %v", c.name, err, c.want)
		}
		if _, _, err := l.dirs.read(c.name); !errors.Is(err, c.want) {
			t.Errorf("read(%q) = %v, want %v", c.name, err, c.want)
		}
	}
	if !exists(l.victim) || !exists(fifo) {
		t.Fatal("a file outside the recordings folders, or a FIFO, was deleted")
	}
	if _, _, err := l.dirs.read(l.wav); err != nil {
		t.Fatalf("read of a real recording = %v", err)
	}
	if err := l.dirs.remove(l.wav); err != nil || exists(l.wav) {
		t.Fatalf("remove of a real recording = %v, exists %v", err, exists(l.wav))
	}
}

// A recordings folder that is itself a link (a bare-metal install's
// /var/lib/... linked to a disk, say) works.
func TestRecordingDirsThroughALinkedFolder(t *testing.T) {
	l := newLayout(t)
	linked := filepath.Join(filepath.Dir(l.media), "linked")
	if err := os.Symlink(l.media, linked); err != nil {
		t.Fatal(err)
	}
	dirs, _ := newRecordingDirs([]string{linked})
	if _, _, err := dirs.read(filepath.Join(linked, "call.wav")); err != nil {
		t.Fatalf("read through the linked folder = %v", err)
	}
}

// ReadRecording itself never blocks on a FIFO or reads a device, and reads
// no more than MaxRecordingDuration of audio.
func TestReadRecordingRefusesFIFOsDevicesAndHugeFiles(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "fifo.wav")
	if err := syscall.Mkfifo(fifo, 0o644); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, _, err := ReadRecording(fifo); done <- err }()
	select {
	case err := <-done:
		if !errors.Is(err, ErrNotRegular) {
			t.Errorf("FIFO: %v, want ErrNotRegular", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ReadRecording blocked on a FIFO")
	}
	if _, _, err := ReadRecording("/dev/zero"); !errors.Is(err, ErrNotRegular) {
		t.Errorf("/dev/zero: %v, want ErrNotRegular", err)
	}
	link := filepath.Join(dir, "link.wav")
	if err := os.Symlink(writeWAV(t, dir, "real.wav"), link); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ReadRecording(link); !errors.Is(err, ErrNotRegular) {
		t.Errorf("link: %v, want ErrNotRegular", err)
	}
	huge := filepath.Join(dir, "huge.wav")
	f, err := os.Create(huge)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(maxWAVBytes + 1); err != nil { // sparse: nothing is written
		t.Fatal(err)
	}
	f.Close()
	if _, _, err := ReadRecording(huge); !errors.Is(err, ErrTooLong) {
		t.Errorf("huge: %v, want ErrTooLong", err)
	}
	if _, err := readCapped(strings.NewReader(strings.Repeat("x", 10))); err != nil {
		t.Errorf("readCapped of a small reader: %v", err)
	}
}

// A forged call_end naming a file outside the recordings folders queues
// nothing, and a forged patch copy's call_end deletes nothing outside them.
func TestEngineRefusesFilenamesOutsideTheRecordings(t *testing.T) {
	l := newLayout(t)
	r := newRig()
	r.e.dirs, r.e.remove = l.dirs, l.dirs.remove

	callEnd := func(seq uint32, callNum int64, freq uint32, filename string) {
		b, err := rp.EncodeControl(1, seq, rp.CallEnd{Identity: rp.Identity{CallNum: callNum, StartTime: 1764000000, ShortName: "ex"},
			Talkgroup: 1001, StartTimeMS: 1764000000100, StopTimeMS: 1764000002100, Freq: freq, TDMASlot: -1,
			PatchedTalkgroups: []int32{}, Filename: filename})
		if err != nil {
			t.Fatal(err)
		}
		r.e.handle(b)
	}
	callEnd(0, 1, 851000000, l.victim)
	callEnd(1, 2, 851012500, l.media+"/../elsewhere/victim.wav")
	callEnd(2, 3, 851025000, l.wav)
	if len(r.up.recs) != 1 || r.up.recs[0].WAV != l.wav {
		t.Fatalf("queued %+v, want only the recording inside the folder", r.up.recs)
	}
	if got := r.m.Get(MetricMalformed, "reason", "filename"); got != 2 {
		t.Errorf("malformed{filename} = %d, want 2", got)
	}

	// A patch copy (a call on call 10's channel, patched to it) whose
	// call_end names the file outside.
	r.e.handle(audio(t, 3, 10, 8000, 160))
	b, _ := rp.EncodeControl(1, 4, rp.Transmission{Identity: rp.Identity{CallNum: 11, StartTime: 1764000000, ShortName: "ex"},
		Talkgroup: 1002, Unit: 8, TimeMS: 1764000000200, Freq: 851000000, TDMASlot: -1, PatchedTalkgroups: []int32{1001}})
	r.e.handle(b)
	if r.m.Sum(MetricPatchCopies) != 1 {
		t.Fatal("call 11 wasn't taken for a patch copy")
	}
	b, _ = rp.EncodeControl(1, 5, rp.CallEnd{Identity: rp.Identity{CallNum: 11, StartTime: 1764000000, ShortName: "ex"},
		Talkgroup: 1002, Freq: 851000000, TDMASlot: -1, PatchedTalkgroups: []int32{1001}, Filename: l.victim})
	r.e.handle(b)
	if !exists(l.victim) {
		t.Fatal("a patch copy's call_end deleted a file outside the recordings folders")
	}
}

// With maxCalls tracked, a new call's audio is dropped and counted, and its
// call_end still queues its recording.
func TestEngineCapsTrackedCalls(t *testing.T) {
	r := newRig()
	for i := range maxCalls + 20 {
		r.e.handle(audio(t, uint32(i), int64(i+1), 8000, 160))
		r.now = r.now.Add(3 * time.Second) // past patchCopyLive, so no call is a copy
	}
	if len(r.e.calls) != maxCalls {
		t.Fatalf("tracking %d calls, want %d", len(r.e.calls), maxCalls)
	}
	if got := r.m.Get(MetricMalformed, "reason", "too_many_calls"); got != 20 {
		t.Errorf("malformed{too_many_calls} = %d, want 20", got)
	}
	b, _ := rp.EncodeControl(1, maxCalls+20, rp.CallEnd{Identity: rp.Identity{CallNum: maxCalls + 20, StartTime: 1764000000, ShortName: "ex"},
		Talkgroup: 1001, Freq: 851000000, TDMASlot: -1, PatchedTalkgroups: []int32{}, Filename: "/media/last.wav"})
	r.e.handle(b)
	if len(r.up.recs) != 1 || len(r.e.calls) != maxCalls {
		t.Fatalf("queued %d, tracking %d; want the untracked call's recording queued", len(r.up.recs), len(r.e.calls))
	}
}

// An entry whose read never finished maxReads times (the client hung or
// stopped in it) is set aside as bad, its WAV kept, and the queue moves on.
// A read that finishes resets the count, so restarts during an outage
// don't.
func TestUploaderSetsAsideAnEntryItCantFinishReading(t *testing.T) {
	dir := t.TempDir()
	wav := writeWAV(t, t.TempDir(), "call.wav")
	u := newTestUploader(t, "http://server.invalid", http.DefaultClient, dir, time.Now)
	u.q.add(rec(1, wav, time.Now()))
	e := u.q.head()

	// Three reads that never finished, each counted on disk.
	for i := 1; i <= maxReads; i++ {
		if !u.q.startRead(e) {
			t.Fatalf("read %d refused", i)
		}
		var f entryFile
		b, _ := os.ReadFile(filepath.Join(dir, e.file))
		if err := json.Unmarshal(b, &f); err != nil || f.Reads != i {
			t.Fatalf("after read %d the file says %d reads (%v)", i, f.Reads, err)
		}
	}

	// After a restart, the entry is set aside without being read.
	u2 := newTestUploader(t, "http://server.invalid", http.DefaultClient, dir, time.Now)
	e2 := u2.q.head()
	if e2 == nil || e2.reads != maxReads {
		t.Fatalf("reloaded entry %+v", e2)
	}
	got := make(chan outcome, 1)
	u2.done = func(_ Recording, o outcome) { got <- o }
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go u2.run(ctx)
	select {
	case o := <-got:
		if o != outBad {
			t.Fatalf("outcome %s, want %s", o, outBad)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the entry was never set aside")
	}
	files, _ := os.ReadDir(dir)
	if len(files) != 1 || !strings.HasSuffix(files[0].Name(), queueExt+queueBadExt) || !exists(wav) {
		t.Fatalf("queue folder %v, WAV exists %v; want the entry moved aside and the WAV kept", files, exists(wav))
	}

	// A read that finishes resets the count.
	u3 := newTestUploader(t, "http://server.invalid", http.DefaultClient, t.TempDir(), time.Now)
	u3.q.add(rec(2, wav, time.Now()))
	e3 := u3.q.head()
	u3.q.startRead(e3)
	u3.q.readDone(e3)
	if e3.reads != 0 {
		t.Fatalf("reads %d after a finished read, want 0", e3.reads)
	}
}
