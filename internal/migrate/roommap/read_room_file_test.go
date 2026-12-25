package roommap

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadRoomFileRespectsSizeCap(t *testing.T) {
	dir := t.TempDir()

	small := filepath.Join(dir, "r00001")
	if err := os.WriteFile(small, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := ReadRoomFile(small)
	if err != nil {
		t.Fatalf("ReadRoomFile(small) error = %v", err)
	}
	if string(got) != "hello" {
		t.Fatalf("ReadRoomFile(small) = %q, want %q", got, "hello")
	}

	// Sparse oversized file (MaxRoomFileBytes + 1) tests the hard cap cleanly.
	oversized := filepath.Join(dir, "r00002")
	f, err := os.Create(oversized)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(MaxRoomFileBytes + 1); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	_, err = ReadRoomFile(oversized)
	if err == nil || !strings.Contains(err.Error(), "exceeds size limit") {
		t.Fatalf("ReadRoomFile(oversized) err = %v, want size limit error", err)
	}
}
