package control

import (
	"path/filepath"
	"testing"
)

func TestOpenPreservesGeneration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "control.v1")
	first, err := OpenWriter(path)
	if err != nil {
		t.Fatal(err)
	}
	first.Publish(7)
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}

	second, err := OpenWriter(path)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	if got := second.Generation(); got != 7 {
		t.Fatalf("generation=%d, want 7", got)
	}
}
