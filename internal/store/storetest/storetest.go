// Package storetest connects tests to the Firestore emulator.
package storetest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"hotel-bellweather/internal/store"
	"os"
	"strings"
	"testing"
	"time"
)

// Project is the emulator project every test uses. Each test gets its own deployment in it.
const Project = "demo-test"

// Name returns a deployment name unique to this test, so tests can share one emulator.
// It fails the test when no emulator is configured: run tests with `make test`, or start
// one and set FIRESTORE_EMULATOR_HOST (see the README).
func Name(t testing.TB) string {
	t.Helper()
	if os.Getenv("FIRESTORE_EMULATOR_HOST") == "" {
		t.Fatal("FIRESTORE_EMULATOR_HOST is not set; run the tests with `make test`, which starts the Firestore emulator")
	}
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	name := strings.NewReplacer("/", "-", " ", "-").Replace(t.Name())
	return name + "-" + hex.EncodeToString(b)
}

// Config returns a configuration for a new deployment with a short lease.
func Config(t testing.TB) store.Config {
	t.Helper()
	return store.Config{Project: Project, Deployment: Name(t), LeaseTTL: 3 * time.Second}
}

// Open opens a store for config and closes it when the test ends.
func Open(t testing.TB, config store.Config) *store.Store {
	t.Helper()
	// Fail rather than hang when the emulator is unreachable.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second+config.LeaseWait)
	defer cancel()
	s, err := store.Open(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}
