package e2e

import (
	"hotel-bellweather/tests/harness"
	"os"
	"testing"
)

func TestServerProcess(t *testing.T) {
	if os.Getenv("HOTEL_TEST_CHILD") != "1" {
		t.Skip("subprocess entry point")
	}
	harness.Serve()
}
