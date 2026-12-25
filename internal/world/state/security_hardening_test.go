package state

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/0xc0de1ab/muhan/internal/migrate/roommap"
	worldload "github.com/0xc0de1ab/muhan/internal/world/load"
	"github.com/0xc0de1ab/muhan/internal/world/model"
)

func TestLegacyRoomDataPathRejectsTraversal(t *testing.T) {
	root := t.TempDir()
	for _, id := range []model.RoomID{
		"room:a/../../../../etc/passwd",
		"room:../secret",
		"room:..",
		`room:a\b`,
		"room:bad\x00id",
		"room:",
	} {
		if path, err := legacyRoomDataPath(root, id); err == nil {
			t.Fatalf("legacyRoomDataPath(%q) = %q, nil; want error", id, path)
		}
	}

	got, err := legacyRoomDataPath(root, "room:00001")
	if err != nil {
		t.Fatalf("legacyRoomDataPath(room:00001) error = %v", err)
	}
	want := filepath.Join(root, "rooms", "r00", "r00001")
	if got != want {
		t.Fatalf("legacyRoomDataPath(room:00001) = %q, want %q", got, want)
	}
}

func TestLoadAndReloadRoomRejectOversizedFile(t *testing.T) {
	root := t.TempDir()
	roomDir := filepath.Join(root, "rooms", "r00")
	if err := os.MkdirAll(roomDir, 0o755); err != nil {
		t.Fatal(err)
	}
	oversized := filepath.Join(roomDir, "r00009")
	f, err := os.Create(oversized)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(roommap.MaxRoomFileBytes + 1); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	loaded := worldload.NewWorld()
	if err := loaded.AddRoom(model.Room{ID: "room:00001", DisplayName: "광장"}); err != nil {
		t.Fatal(err)
	}
	w := NewWorld(loaded)
	defer w.Close()
	w.SetDBRoot(root)

	if err := w.LoadRoom("room:00009"); err == nil || !strings.Contains(err.Error(), "exceeds size limit") {
		t.Fatalf("LoadRoom(oversized) err = %v, want size limit error", err)
	}

	// Register room:00009 in memory and verify ReloadRoom also rejects oversized file.
	w.mu.Lock()
	w.rooms["room:00009"] = model.Room{ID: "room:00009", DisplayName: "기존방"}
	w.mu.Unlock()
	if err := w.ReloadRoom("room:00009"); err == nil || !strings.Contains(err.Error(), "exceeds size limit") {
		t.Fatalf("ReloadRoom(oversized) err = %v, want size limit error", err)
	}
}

func TestSaveFileMuConcurrentPlayerSavesRemainValidAndLatest(t *testing.T) {
	root := t.TempDir()
	loaded := worldload.NewWorld()
	_ = loaded.AddRoom(model.Room{ID: "room:00001", DisplayName: "광장"})
	_ = loaded.AddPlayer(model.Player{
		ID:          "player:tester",
		DisplayName: "tester",
		CreatureID:  "creature:tester",
		RoomID:      "room:00001",
	})
	_ = loaded.AddCreature(model.Creature{
		ID:          "creature:tester",
		Kind:        model.CreatureKindPlayer,
		DisplayName: "tester",
		PlayerID:    "player:tester",
		RoomID:      "room:00001",
		Stats:       map[string]int{"gold": 0},
	})
	w := NewWorld(loaded)
	defer w.Close()
	w.SetDBRoot(root)

	const iterations = 25
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 1; i <= iterations; i++ {
			_ = w.SetCreatureStat("creature:tester", "gold", i)
			if err := w.SavePlayer("player:tester"); err != nil {
				t.Errorf("concurrent SavePlayer #1 iter %d: %v", i, err)
			}
		}
	}()
	go func() {
		defer wg.Done()
		for i := 1; i <= iterations; i++ {
			if err := w.SavePlayer("player:tester"); err != nil {
				t.Errorf("concurrent SavePlayer #2 iter %d: %v", i, err)
			}
		}
	}()
	wg.Wait()

	// Final save after concurrent mutations must reflect the latest state cleanly.
	if err := w.SetCreatureStat("creature:tester", "gold", 999); err != nil {
		t.Fatal(err)
	}
	if err := w.SavePlayer("player:tester"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(root, "player", "json", "tester.json"))
	if err != nil {
		t.Fatal(err)
	}
	var saved PlayerSaveData
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatalf("saved JSON corrupted: %v", err)
	}
	if saved.Creature == nil || saved.Creature.Stats["gold"] != 999 {
		t.Fatalf("saved gold = %+v, want 999", saved.Creature)
	}
}

func TestQueueFlushDirtyWhenQueueFullKeepsDirtyAndRetriesNextFlush(t *testing.T) {
	root := t.TempDir()
	loaded := worldload.NewWorld()
	_ = loaded.AddRoom(model.Room{ID: "room:00001", DisplayName: "광장"})
	_ = loaded.AddPlayer(model.Player{
		ID:          "player:queued",
		DisplayName: "queued",
		CreatureID:  "creature:queued",
		RoomID:      "room:00001",
	})
	_ = loaded.AddCreature(model.Creature{
		ID:          "creature:queued",
		Kind:        model.CreatureKindPlayer,
		DisplayName: "queued",
		PlayerID:    "player:queued",
		RoomID:      "room:00001",
		Stats:       map[string]int{"gold": 42},
	})
	w := NewWorld(loaded)
	defer w.Close()
	w.SetDBRoot(root)

	w.MarkPlayerDirty("player:queued")

	// Swap saveQueue with a full 1-slot unconsumed channel to deterministically
	// exercise the queue-full rejection path without stalling backgroundSaver.
	w.saveQueueMu.Lock()
	origQueue := w.saveQueue
	fullQueue := make(chan saveRequest, 1)
	fullQueue <- saveRequest{}
	w.saveQueue = fullQueue
	w.saveQueueMu.Unlock()

	if queued := w.QueueFlushDirty(); queued {
		t.Fatal("QueueFlushDirty() = true on full queue, want false")
	}

	// Restore the real queue and verify the player stayed dirty and flushes cleanly.
	w.saveQueueMu.Lock()
	w.saveQueue = origQueue
	w.saveQueueMu.Unlock()

	if queued := w.QueueFlushDirty(); !queued {
		t.Fatal("QueueFlushDirty() = false after queue restored, want true")
	}
	w.FlushSaveQueue()

	savePath := filepath.Join(root, "player", "json", "queued.json")
	if _, err := os.Stat(savePath); err != nil {
		t.Fatalf("expected persisted file after retry flush at %s: %v", savePath, err)
	}
}

func TestSetCreatureStatLevelMirrorsCanonicalLevel(t *testing.T) {
	loaded := worldload.NewWorld()
	if err := loaded.AddRoom(model.Room{ID: "room:00001", DisplayName: "광장"}); err != nil {
		t.Fatal(err)
	}
	if err := loaded.AddPlayer(model.Player{
		ID:          "player:lvl",
		DisplayName: "lvl",
		CreatureID:  "creature:lvl",
		RoomID:      "room:00001",
	}); err != nil {
		t.Fatal(err)
	}
	if err := loaded.AddCreature(model.Creature{
		ID:          "creature:lvl",
		Kind:        model.CreatureKindPlayer,
		DisplayName: "lvl",
		PlayerID:    "player:lvl",
		Level:       1,
		RoomID:      "room:00001",
		Stats:       map[string]int{"level": 1},
	}); err != nil {
		t.Fatal(err)
	}
	w := NewWorld(loaded)
	defer w.Close()

	if err := w.SetCreatureStat("creature:lvl", "level", 42); err != nil {
		t.Fatal(err)
	}
	c, ok := w.Creature("creature:lvl")
	if !ok {
		t.Fatal("creature missing")
	}
	if c.Level != 42 || c.Stats["level"] != 42 {
		t.Fatalf("level mismatch after SetCreatureStat: Level=%d Stats[level]=%d, want 42/42", c.Level, c.Stats["level"])
	}
}
