package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBoundedAgentLogCapsSize(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "agent.log")
	if err := os.WriteFile(p+".1", []byte("legacy"), 0o644); err != nil {
		t.Fatal(err)
	}
	w, err := openBoundedLog(p, 160)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 12; i++ {
		if _, err := w.Write([]byte("2026-11-27 agent event line 0123456789\n")); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := w.Write([]byte("newest-agent-line\n")); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p + ".1"); !os.IsNotExist(err) {
		t.Fatalf("legacy backup file %s.1 still exists: %v", p, err)
	}
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) > 160 || !strings.Contains(string(data), "newest-agent-line") {
		t.Fatalf("agent.log size=%d content=%q", len(data), string(data))
	}
}
