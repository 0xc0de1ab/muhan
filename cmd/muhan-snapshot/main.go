package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/0xc0de1ab/muhan/internal/migrate/snapshot"
)

func main() {
	root := flag.String("root", ".", "legacy Muhan data root")
	out := flag.String("out", "", "snapshot JSONL output path; stdout when empty")
	flag.Parse()

	if err := writeSnapshot(*root, *out); err != nil {
		fmt.Fprintf(os.Stderr, "snapshot: %v\n", err)
		os.Exit(2)
	}
}

func writeSnapshot(root, out string) error {
	if out == "" {
		return snapshot.WriteJSONL(os.Stdout, snapshot.Options{Root: root})
	}
	dir := filepath.Dir(out)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmpFile, err := os.CreateTemp(dir, ".snapshot-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	renamed := false
	defer func() {
		if !renamed {
			_ = tmpFile.Close()
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmpFile.Chmod(0o600); err != nil {
		return err
	}
	if err := snapshot.WriteJSONL(tmpFile, snapshot.Options{Root: root}); err != nil {
		return err
	}
	if err := tmpFile.Sync(); err != nil {
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, out); err != nil {
		return err
	}
	renamed = true
	return nil
}
