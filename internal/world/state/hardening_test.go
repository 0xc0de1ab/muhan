package state

import (
	"math"
	"sync"
	"testing"

	"github.com/0xc0de1ab/muhan/internal/world/load"
	"github.com/0xc0de1ab/muhan/internal/world/model"
)

func TestCloseAndQueueSaveConcurrentNoPanicOrRace(t *testing.T) {
	src := load.NewWorld()
	src.Players["player:alice"] = model.Player{
		ID:         "player:alice",
		CreatureID: "creature:alice",
		RoomID:     "room:start",
	}
	src.Creatures["creature:alice"] = model.Creature{
		ID:       "creature:alice",
		Kind:     model.CreatureKindPlayer,
		PlayerID: "player:alice",
		RoomID:   "room:start",
	}
	src.Rooms["room:start"] = model.Room{ID: "room:start"}

	t.Setenv(testDisablePersistenceEnv, "1")
	w := NewWorld(src)

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				w.QueueSave("player:alice", "")
				w.QueueBoardSave("", 1)
				w.FlushSaveQueue()
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		w.Close()
		w.Close()
	}()
	wg.Wait()
}

func TestTransferCreatureGoldOverflowRejected(t *testing.T) {
	src := load.NewWorld()
	src.Creatures["creature:from"] = model.Creature{
		ID:    "creature:from",
		Kind:  model.CreatureKindPlayer,
		Stats: map[string]int{"gold": 50},
	}
	src.Creatures["creature:to"] = model.Creature{
		ID:    "creature:to",
		Kind:  model.CreatureKindPlayer,
		Stats: map[string]int{"gold": math.MaxInt - 10},
	}
	w := NewWorld(src)
	defer w.Close()

	_, _, ok, err := w.TransferCreatureGold("creature:from", "creature:to", 25)
	if err == nil || ok {
		t.Fatalf("TransferCreatureGold overflow = ok=%v err=%v, want overflow error", ok, err)
	}
	from, _ := w.Creature("creature:from")
	to, _ := w.Creature("creature:to")
	if from.Stats["gold"] != 50 || to.Stats["gold"] != math.MaxInt-10 {
		t.Fatalf("gold mutated on overflow failure: from=%d to=%d", from.Stats["gold"], to.Stats["gold"])
	}
}

func TestFlushDirtyPreservesConcurrentSubSecondMark(t *testing.T) {
	src := load.NewWorld()
	src.Players["player:alice"] = model.Player{
		ID:         "player:alice",
		CreatureID: "creature:alice",
		RoomID:     "room:start",
	}
	src.Creatures["creature:alice"] = model.Creature{
		ID:       "creature:alice",
		Kind:     model.CreatureKindPlayer,
		PlayerID: "player:alice",
		RoomID:   "room:start",
	}
	src.Rooms["room:start"] = model.Room{ID: "room:start"}
	w := NewWorld(src)
	defer w.Close()
	w.SetDBRoot(t.TempDir())

	w.MarkPlayerDirty("player:alice")
	w.dirtyMu.Lock()
	snapSeq := w.playerDirtySeq["player:alice"]
	w.dirtyMu.Unlock()

	// Simulate a second MarkPlayerDirty occurring inside the same second while save is in flight.
	w.MarkPlayerDirty("player:alice")

	w.dirtyMu.Lock()
	if w.playerDirtySeq["player:alice"] == snapSeq {
		w.dirtyMu.Unlock()
		t.Fatal("expected playerDirtySeq to advance on second mark")
	}
	w.dirtyMu.Unlock()
}

func TestEnsureBankRootPreservesExistingMetadataWhenRootMissing(t *testing.T) {
	src := load.NewWorld()
	src.Players["player:alice"] = model.Player{ID: "player:alice"}
	bankID := model.BankID("bank:player:player:alice")
	src.Banks[bankID] = model.BankAccount{
		ID:            bankID,
		Kind:          "player",
		OwnerName:     "player:alice",
		OwnerPlayerID: "player:alice",
		Metadata:      model.Metadata{LegacyKind: "preserved"},
		Objects:       model.ObjectRefList{ObjectIDs: []model.ObjectInstanceID{"object:missing-root"}},
	}
	w := NewWorld(src)
	defer w.Close()

	acc, root, err := w.EnsurePlayerBankRoot("player:alice")
	if err != nil {
		t.Fatalf("EnsurePlayerBankRoot() error = %v", err)
	}
	if acc.Metadata.LegacyKind != "preserved" {
		t.Fatalf("bank metadata clobbered: got %q, want preserved", acc.Metadata.LegacyKind)
	}
	if root.ID.IsZero() || len(acc.Objects.ObjectIDs) != 1 || acc.Objects.ObjectIDs[0] != root.ID {
		t.Fatalf("reattached bank root = %+v, root = %+v", acc.Objects, root)
	}
}

func TestCreatureEnemiesReturnsDefensiveClone(t *testing.T) {
	w := NewWorld(nil)
	defer w.Close()

	w.enemies["creature:alice"] = []string{"dragon"}
	got, err := w.CreatureEnemies("creature:alice")
	if err != nil {
		t.Fatal(err)
	}
	got[0] = "tampered"

	again, err := w.CreatureEnemies("creature:alice")
	if err != nil {
		t.Fatal(err)
	}
	if len(again) != 1 || again[0] != "dragon" {
		t.Fatalf("CreatureEnemies returned shared slice: got %v", again)
	}
}

func TestRoomFilePathRejectsTraversal(t *testing.T) {
	w := NewWorld(nil)
	defer w.Close()
	w.SetDBRoot(t.TempDir())

	for _, badID := range []model.RoomID{"room:../escape", "room:-1", "room:a/b"} {
		if err := w.LoadRoom(badID); err == nil {
			t.Fatalf("LoadRoom(%q) succeeded, want error", badID)
		}
	}
}

func TestDustPlayerRemovesObjectsAndBank(t *testing.T) {
	src := load.NewWorld()
	src.Rooms["room:plaza"] = model.Room{
		ID:          "room:plaza",
		PlayerIDs:   []model.PlayerID{"player:alice"},
		CreatureIDs: []model.CreatureID{"creature:alice"},
	}
	src.Players["player:alice"] = model.Player{
		ID:         "player:alice",
		CreatureID: "creature:alice",
		RoomID:     "room:plaza",
	}
	src.Creatures["creature:alice"] = model.Creature{
		ID:        "creature:alice",
		Kind:      model.CreatureKindPlayer,
		PlayerID:  "player:alice",
		RoomID:    "room:plaza",
		Inventory: model.ObjectRefList{ObjectIDs: []model.ObjectInstanceID{"obj:sword"}},
	}
	src.Objects["obj:sword"] = model.ObjectInstance{
		ID:          "obj:sword",
		PrototypeID: "proto:sword",
		Location:    model.ObjectLocation{CreatureID: "creature:alice", Slot: "inventory"},
	}
	bankID := model.BankID("bank:player:player:alice")
	src.Banks[bankID] = model.BankAccount{
		ID:            bankID,
		Kind:          "player",
		OwnerPlayerID: "player:alice",
		Objects:       model.ObjectRefList{ObjectIDs: []model.ObjectInstanceID{"obj:bank-item"}},
	}
	src.Objects["obj:bank-item"] = model.ObjectInstance{
		ID:          "obj:bank-item",
		PrototypeID: "proto:ring",
		Location:    model.ObjectLocation{BankID: bankID, Slot: "bank"},
	}

	w := NewWorld(src)
	defer w.Close()
	if err := w.DustPlayer("player:alice"); err != nil {
		t.Fatalf("DustPlayer() error = %v", err)
	}
	if _, ok := w.Object("obj:sword"); ok {
		t.Fatal("carried object still present after DustPlayer")
	}
	if _, ok := w.Bank(bankID); ok {
		t.Fatal("player bank still present after DustPlayer")
	}
	if _, ok := w.Object("obj:bank-item"); ok {
		t.Fatal("bank object still present after DustPlayer")
	}
}

func TestProficiencyRankHighValueDoesNotPanic(t *testing.T) {
	if got := stateProficiencyRank(500_000_000, [12]int64{0, 10, 20, 30, 40, 50, 60, 70, 80, 90, 100, 500_000_000}); got != 100 {
		t.Fatalf("stateProficiencyRank(500M) = %d, want 100", got)
	}
	if got := stateProficiencyRank(math.MaxInt, [12]int64{0, 10, 20, 30, 40, 50, 60, 70, 80, 90, 100, 500_000_000}); got != 100 {
		t.Fatalf("stateProficiencyRank(MaxInt) = %d, want 100", got)
	}
	if got := stateProficiencyRank(-5, [12]int64{0, 10, 20, 30, 40, 50, 60, 70, 80, 90, 100, 500_000_000}); got != 0 {
		t.Fatalf("stateProficiencyRank(-5) = %d, want 0", got)
	}
}
