package telemetry

import (
	"runtime"
	"testing"
)

func TestSnapshot(t *testing.T) {
	s := Snapshot("0.1.0")
	if s.OS != runtime.GOOS || s.Arch != runtime.GOARCH {
		t.Fatalf("os/arch mismatch: %+v", s)
	}
	if s.Hostname == "" || s.Runner != "0.1.0" {
		t.Fatalf("missing hostname/runner: %+v", s)
	}
	if s.CPUCount < 1 {
		t.Fatalf("cpu count = %d", s.CPUCount)
	}
}
