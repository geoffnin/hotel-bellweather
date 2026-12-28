// Package telemetry writes the server's event log: length-delimited
// bellweather.telemetry.v1.Event records in local files, one file at a time,
// rotated at a size limit. Uploading finished files is a separate step.
package telemetry

import (
	"bufio"
	"errors"
	"fmt"
	"hotel-bellweather/internal/telemetry/telemetrypb"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"google.golang.org/protobuf/encoding/protodelim"
)

// RotateBytes is the default size at which a log file is closed and a new one started.
const RotateBytes int64 = 50 << 20

// Writer appends events to files named events-<UTC start>-<pid>-<seq>.binpb in Dir.
// It is safe for concurrent use. Every record is flushed, so a crash loses at
// most the record being written.
type Writer struct {
	Dir         string
	RotateBytes int64

	mu      sync.Mutex
	file    *os.File
	buf     *bufio.Writer
	written int64
	seq     int
	started string
}

// Open makes dir if needed and returns a writer; the first file is created on
// the first write.
func Open(dir string) (*Writer, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return &Writer{Dir: dir, RotateBytes: RotateBytes, started: time.Now().UTC().Format("20060102T150405Z")}, nil
}

// Write appends one event.
func (w *Writer) Write(e *telemetrypb.Event) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file != nil && w.written >= w.RotateBytes {
		if err := w.closeFile(); err != nil {
			return err
		}
	}
	if w.file == nil {
		w.seq++
		// The process id keeps two servers sharing a directory (a blue/green
		// deploy) apart; a name already taken moves on to the next number.
		var f *os.File
		for {
			name := filepath.Join(w.Dir, fmt.Sprintf("events-%s-%d-%04d.binpb", w.started, os.Getpid(), w.seq))
			var err error
			f, err = os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
			if err == nil {
				break
			}
			if !errors.Is(err, fs.ErrExist) {
				return err
			}
			w.seq++
		}
		w.file, w.buf, w.written = f, bufio.NewWriter(f), 0
	}
	n, err := protodelim.MarshalTo(w.buf, e)
	w.written += int64(n)
	if err == nil {
		err = w.buf.Flush()
	}
	if err != nil {
		// A failed write sticks to the buffer; start a fresh file next time so
		// logging resumes once the disk recovers.
		_ = w.closeFile()
		return err
	}
	return nil
}

func (w *Writer) closeFile() error {
	if w.file == nil {
		return nil
	}
	err := errors.Join(w.buf.Flush(), w.file.Close())
	w.file, w.buf = nil, nil
	return err
}

// Close flushes and closes the current file.
func (w *Writer) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.closeFile()
}

// ReadFile calls fn for every event in a log file, in order.
func ReadFile(path string, fn func(*telemetrypb.Event) error) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	r := bufio.NewReader(f)
	for {
		e := &telemetrypb.Event{}
		err := protodelim.UnmarshalFrom(r, e)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if err := fn(e); err != nil {
			return err
		}
	}
}

// File is one log file that a single writer fills from start to end, such
// as one game's log. Every record is flushed as it is written. It is not
// safe for concurrent use.
type File struct {
	Path string
	file *os.File
	buf  *bufio.Writer
}

// CreateFile makes a new log file at path, and the directory it is in.
func CreateFile(path string) (*File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	return &File{Path: path, file: f, buf: bufio.NewWriter(f)}, nil
}

// Write appends one event.
func (f *File) Write(e *telemetrypb.Event) error {
	if _, err := protodelim.MarshalTo(f.buf, e); err != nil {
		return err
	}
	return f.buf.Flush()
}

// Close flushes and closes the file.
func (f *File) Close() error {
	return errors.Join(f.buf.Flush(), f.file.Close())
}
