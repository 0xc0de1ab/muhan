package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/0xc0de1ab/muhan/internal/world/model"
)

// #32: The suicide sink deletes files by player display/account name.
// A traversal name must not delete files outside the data root OR traverse
// into sibling directories (e.g. rooms/) inside the data root.

func writeSuicideTestFile(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func assertSuicideFileExists(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("expected file %q to exist: %v", path, err)
	}
}

func assertSuicideFileRemoved(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected file %q to be removed, stat err = %v", path, err)
	}
}

func TestServerSuicideSinkPlayerFilesConfined(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "data")

	legitSave := filepath.Join(root, "player", "temp", "hero")
	legitJSON := filepath.Join(root, "player", "json", "hero.json")
	writeSuicideTestFile(t, legitSave)
	writeSuicideTestFile(t, legitJSON)

	outsideCanary := filepath.Join(base, "canary_player")
	inRootRoomCanary := filepath.Join(root, "rooms", "r00", "r00001")
	writeSuicideTestFile(t, outsideCanary)
	writeSuicideTestFile(t, inRootRoomCanary)

	sink := serverSuicideSink{
		root: root,
		logf: func(string, ...any) {},
	}

	hero := model.Player{ID: "player:hero", DisplayName: "hero"}
	if err := sink.removePlayerFiles("player:hero", hero); err != nil {
		t.Fatalf("removePlayerFiles(hero) error = %v", err)
	}
	assertSuicideFileRemoved(t, legitSave)
	assertSuicideFileRemoved(t, legitJSON)

	// Outside-root traversal attempt.
	evilOutside := model.Player{ID: "player:evil", DisplayName: "../../../canary_player"}
	if err := sink.removePlayerFiles("player:evil", evilOutside); err != nil {
		t.Fatalf("removePlayerFiles(evilOutside) error = %v", err)
	}
	assertSuicideFileExists(t, outsideCanary)

	// In-root sibling traversal attempt (Codex P1 on PR #42).
	evilSibling := model.Player{ID: "player:evil2", DisplayName: "../../rooms/r00/r00001"}
	if err := sink.removePlayerFiles("player:evil2", evilSibling); err != nil {
		t.Fatalf("removePlayerFiles(evilSibling) error = %v", err)
	}
	assertSuicideFileExists(t, inRootRoomCanary)
}

func TestServerSuicideSinkBankFilesConfined(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "data")

	legitBank := filepath.Join(root, "player", "bank", "hero")
	legitBankJSON := filepath.Join(root, "player", "bank", "json", "hero.json")
	writeSuicideTestFile(t, legitBank)
	writeSuicideTestFile(t, legitBankJSON)

	outsideCanary := filepath.Join(base, "canary_bank")
	inRootRoomCanary := filepath.Join(root, "rooms", "r00", "r00002")
	writeSuicideTestFile(t, outsideCanary)
	writeSuicideTestFile(t, inRootRoomCanary)

	sink := serverSuicideSink{
		root: root,
		logf: func(string, ...any) {},
	}

	hero := model.Player{ID: "player:hero", DisplayName: "hero"}
	if err := sink.removeBankFiles("player:hero", hero); err != nil {
		t.Fatalf("removeBankFiles(hero) error = %v", err)
	}
	assertSuicideFileRemoved(t, legitBank)
	assertSuicideFileRemoved(t, legitBankJSON)

	evilOutside := model.Player{ID: "player:evil", DisplayName: "../../../canary_bank"}
	if err := sink.removeBankFiles("player:evil", evilOutside); err != nil {
		t.Fatalf("removeBankFiles(evilOutside) error = %v", err)
	}
	assertSuicideFileExists(t, outsideCanary)

	evilSibling := model.Player{ID: "player:evil2", DisplayName: "../../rooms/r00/r00002"}
	if err := sink.removeBankFiles("player:evil2", evilSibling); err != nil {
		t.Fatalf("removeBankFiles(evilSibling) error = %v", err)
	}
	assertSuicideFileExists(t, inRootRoomCanary)
}

func TestServerSuicideSafeChildPathRejectsSiblingAndOutsideTraversal(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data", "player", "temp")
	if path, ok := serverSafeChildPath(dir, "hero"); !ok || path != filepath.Join(dir, "hero") {
		t.Fatalf("serverSafeChildPath(hero) = %q, %v; want valid child path", path, ok)
	}
	for _, bad := range []string{
		"",
		".",
		"..",
		"../other",
		"../../rooms/r00/r00001",
		"../../../canary",
		"a/b",
		`a\b`,
		"/etc/passwd",
		"bad\x00name",
	} {
		if path, ok := serverSafeChildPath(dir, bad); ok {
			t.Fatalf("serverSafeChildPath(%q) = %q, true; want refusal", bad, path)
		}
	}
}
