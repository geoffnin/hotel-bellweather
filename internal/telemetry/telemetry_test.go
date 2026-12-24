package telemetry

import (
	"hotel-bellweather/internal/telemetry/telemetrypb"
	"os"
	"path/filepath"
	"testing"
)

func TestWriteRotateRead(t *testing.T) {
	dir := t.TempDir()
	w, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	w.RotateBytes = 30
	for i := 0; i < 5; i++ {
		e := &telemetrypb.Event{TimeMs: int64(i), Game: "G", Payload: &telemetrypb.Event_BotCommand{BotCommand: &telemetrypb.BotCommand{Text: "ring bell"}}}
		if err := w.Write(e); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "events-*.binpb"))
	if len(files) < 2 {
		t.Fatalf("want rotation into several files, got %d", len(files))
	}
	var times []int64
	for _, f := range files {
		if err := ReadFile(f, func(e *telemetrypb.Event) error {
			times = append(times, e.GetTimeMs())
			if c := e.GetBotCommand(); c.GetText() != "ring bell" {
				t.Fatalf("command not kept: %v", c)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	if len(times) != 5 || times[0] != 0 || times[4] != 4 {
		t.Fatalf("events out of order or lost: %v", times)
	}
}

func TestReadFileRejectsTruncated(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.binpb")
	if err := os.WriteFile(path, []byte{0x20, 0x01}, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ReadFile(path, func(*telemetrypb.Event) error { return nil }); err == nil {
		t.Fatal("a truncated record must be an error")
	}
}

func TestNameCollisionMovesOn(t *testing.T) {
	dir := t.TempDir()
	a, _ := Open(dir)
	b, _ := Open(dir)
	b.started = a.started
	e := &telemetrypb.Event{Game: "G"}
	if err := a.Write(e); err != nil {
		t.Fatal(err)
	}
	if err := b.Write(e); err != nil {
		t.Fatalf("a taken name must not drop the event: %v", err)
	}
	_ = a.Close()
	_ = b.Close()
	if files, _ := filepath.Glob(filepath.Join(dir, "*.binpb")); len(files) != 2 {
		t.Fatalf("want 2 files, got %v", files)
	}
}

func TestWriteRecoversAfterFailure(t *testing.T) {
	dir := t.TempDir()
	w, _ := Open(dir)
	e := &telemetrypb.Event{Game: "G"}
	if err := w.Write(e); err != nil {
		t.Fatal(err)
	}
	_ = w.file.Close() // Simulate the disk failing under the open file.
	if err := w.Write(e); err == nil {
		t.Fatal("want an error from the closed file")
	}
	if err := w.Write(e); err != nil {
		t.Fatalf("logging should resume in a new file: %v", err)
	}
	_ = w.Close()
}
