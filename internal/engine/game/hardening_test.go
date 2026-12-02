package game

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	enginecmd "github.com/0xc0de1ab/muhan/internal/engine/command"
	"github.com/0xc0de1ab/muhan/internal/session"
	worldload "github.com/0xc0de1ab/muhan/internal/world/load"
	"github.com/0xc0de1ab/muhan/internal/world/model"
	"github.com/0xc0de1ab/muhan/internal/world/state"
)

func TestLoopUnregisterSessionIdempotentAndCleansActiveEffects(t *testing.T) {
	closeCount := 0
	loop := NewLoop(enginecmd.Dispatcher{}, WithSessionCloseHandler(func(id session.ID) {
		closeCount++
	}))
	cmds := make(chan session.Command, 1)
	if err := loop.RegisterSession("s1", cmds, "player:alice"); err != nil {
		t.Fatal(err)
	}
	loop.mu.Lock()
	loop.activeEffects[model.CreatureID("player:alice")] = map[string]int64{"PUPDMG": 999}
	loop.mu.Unlock()

	loop.UnregisterSession("s1")
	loop.UnregisterSession("s1")

	if closeCount != 1 {
		t.Fatalf("closeCount = %d, want 1", closeCount)
	}
	loop.mu.Lock()
	_, exists := loop.activeEffects[model.CreatureID("player:alice")]
	loop.mu.Unlock()
	if exists {
		t.Fatal("activeEffects entry was not removed on UnregisterSession")
	}
}

func TestLoopFinalizeUnexpectedPlayerDeathSkipsDisconnect(t *testing.T) {
	run := func(returnStatus enginecmd.Status) model.RoomID {
		loaded := worldload.NewWorld()
		mustAddLoopRoom(t, loaded, model.Room{ID: "room:01008", DisplayName: "환생"})
		mustAddLoopRoom(t, loaded, model.Room{ID: "room:02000", DisplayName: "전장"})
		mustAddLoopPlayer(t, loaded, model.Player{
			ID:          "player:alice",
			DisplayName: "Alice",
			CreatureID:  "creature:alice",
			RoomID:      "room:02000",
		})
		mustAddLoopCreature(t, loaded, model.Creature{
			ID:          "creature:alice",
			Kind:        model.CreatureKindPlayer,
			DisplayName: "Alice",
			PlayerID:    "player:alice",
			RoomID:      "room:02000",
			Stats:       map[string]int{"hpCurrent": 20, "hpMax": 20},
		})
		world := state.NewWorld(loaded)
		dispatcher := testDispatcher(t, func(ctx *enginecmd.Context, _ enginecmd.ResolvedCommand) (enginecmd.Status, error) {
			if err := world.SetCreatureStat("creature:alice", "hpCurrent", 0); err != nil {
				t.Fatal(err)
			}
			return returnStatus, nil
		})
		loop := NewLoop(dispatcher, WithWorld(world))
		cmds := make(chan session.Command, 4)
		registerTestSession(t, loop, "s1", cmds, "player:alice")

		if err := loop.HandleEvent(context.Background(), session.Event{SessionID: "s1", Kind: session.EventLine, Line: "봐"}); err != nil {
			t.Fatal(err)
		}
		p, _ := world.Player("player:alice")
		return p.RoomID
	}

	if roomID := run(enginecmd.StatusDefault); roomID == "room:02000" {
		t.Fatalf("player still in %q after fatal command; expected PlayerDeath relocation", roomID)
	}
	if roomID := run(enginecmd.StatusDisconnect); roomID != "room:02000" {
		t.Fatalf("player room = %q on StatusDisconnect, want %q (death skipped)", roomID, "room:02000")
	}
}

func TestFindRoomUsesCanonicalRoomID(t *testing.T) {
	w := &mockExitWorld{
		rooms: map[model.RoomID]model.Room{
			"room:1": {ID: "room:00001", DisplayName: "canonical"},
		},
	}
	room, id, ok := findRoom(w, 1)
	if !ok {
		t.Fatal("findRoom() = false, want true")
	}
	if id != "room:00001" || room.DisplayName != "canonical" {
		t.Fatalf("findRoom() = (%q, %q), want canonical room:00001", room.DisplayName, id)
	}
}

func TestActiveLegacyBonusAndProficiencyPercentBounds(t *testing.T) {
	for _, stat := range []int{-10, -1, 0, 18, 95, 96, 500} {
		got := activeLegacyBonus(stat)
		if stat < 0 && got != -4 {
			t.Fatalf("activeLegacyBonus(%d) = %d, want -4", stat, got)
		}
		if stat >= len(bonusTable) && got != 9 {
			t.Fatalf("activeLegacyBonus(%d) = %d, want 9", stat, got)
		}
	}

	prof := [12]int64{0, 2304, 3072, 4320, 5730, 48000, 93642, 501000, 805464, 2085000, 2804424, 500000000}
	for _, n := range []int{-100, 0, 1000, 2804424, 500000000, 1 << 50} {
		got := legacyProficiencyPercent(n, prof)
		if n <= 0 && got != 0 {
			t.Fatalf("legacyProficiencyPercent(%d) = %d, want 0", n, got)
		}
		if n >= 2804424 && got != 100 {
			t.Fatalf("legacyProficiencyPercent(%d) = %d, want 100", n, got)
		}
	}
}

func TestUpdatePlayerStatusesLightDecayAndPupdmgClamp(t *testing.T) {
	w := newMockUpdatePlyWorld()
	w.activeSessions = []ActiveSession{{ID: "s1", ActorID: "player:alice"}}
	w.sessionActors["s1"] = struct {
		creatureID model.CreatureID
		playerID   model.PlayerID
		ok         bool
	}{creatureID: "creature:alice", playerID: "player:alice", ok: true}

	w.rooms["room:1"] = model.Room{ID: "room:1"}
	w.creatures["creature:alice"] = model.Creature{
		ID:          "creature:alice",
		DisplayName: "Alice",
		RoomID:      "room:1",
		Metadata:    model.Metadata{Tags: []string{"PUPDMG"}},
		Equipment: map[string]model.ObjectInstanceID{
			"held": "object:lantern",
		},
		Stats: map[string]int{
			"strength":  2,
			"pDice":     1,
			"hpCurrent": 10,
			"hpMax":     20,
			"mpCurrent": 5,
			"mpMax":     10,
		},
	}
	w.players["player:alice"] = model.Player{
		ID:         "player:alice",
		CreatureID: "creature:alice",
		Metadata:   model.Metadata{Tags: []string{"PUPDMG"}},
	}
	w.SetEffectExpiration("creature:alice", "PUPDMG", 900)
	w.objectPrototypes["proto:lantern"] = model.ObjectPrototype{
		ID:          "proto:lantern",
		Kind:        model.ObjectKindLightSource,
		DisplayName: "초롱",
	}
	w.objects["object:lantern"] = model.ObjectInstance{
		ID:          "object:lantern",
		PrototypeID: "proto:lantern",
		Metadata:    model.Metadata{Tags: []string{"OLIGHT"}},
		Properties: map[string]string{
			"type":    "12",
			"charges": "2",
		},
	}

	UpdatePlayerStatuses(w, 1000)

	c, _ := w.Creature("creature:alice")
	if c.Stats["hpMax"] != 1 || c.Stats["mpMax"] != 0 || c.Stats["pDice"] != 0 {
		t.Fatalf("clamped PUPDMG expiry stats = hpMax:%d mpMax:%d pDice:%d, want 1/0/0", c.Stats["hpMax"], c.Stats["mpMax"], c.Stats["pDice"])
	}
	obj := w.objects["object:lantern"]
	if obj.Properties["shotsCurrent"] != "1" || obj.Properties["charges"] != "1" {
		t.Fatalf("tick 1 light props = %+v, want shotsCurrent=1 charges=1", obj.Properties)
	}

	UpdatePlayerStatuses(w, 1061)

	obj = w.objects["object:lantern"]
	if obj.Properties["shotsCurrent"] != "0" || obj.Properties["charges"] != "0" {
		t.Fatalf("tick 2 light props = %+v, want shotsCurrent=0 charges=0", obj.Properties)
	}
	msgs := strings.Join(w.writtenTexts["s1"], "\n")
	if !strings.Contains(msgs, "꺼졌습니다.") {
		t.Fatalf("expected lantern burn-out message on 2nd tick, got %q", msgs)
	}
}

func TestGroupMoveBlocksBlindAndAttackCooldownFollowers(t *testing.T) {
	run := func(blindBob, cooldownDave bool) []string {
		world := state.NewWorld(socialWorld(t))
		groups := NewGroupMemory()

		if blindBob {
			if _, err := world.UpdateCreatureTags("creature:bob", []string{"PBLIND"}, nil); err != nil {
				t.Fatal(err)
			}
		}
		if cooldownDave {
			if _, _, err := world.UseCreatureCooldown("creature:dave", "attack", time.Now().Unix(), 30); err != nil {
				t.Fatal(err)
			}
		}

		leader, _ := world.Player("player:alice")
		bob, _ := world.Player("player:bob")
		dave, _ := world.Player("player:dave")
		groups.Follow(string(bob.ID), string(leader.ID))
		groups.Follow(string(dave.ID), string(leader.ID))

		var movedActors []string
		handler := NewGroupMoveHandler(world, groups, func(ctx *enginecmd.Context, resolved enginecmd.ResolvedCommand) (enginecmd.Status, error) {
			if err := world.MovePlayer(model.PlayerID(ctx.ActorID), "동"); err != nil {
				return enginecmd.StatusDefault, err
			}
			movedActors = append(movedActors, ctx.ActorID)
			return enginecmd.StatusDefault, nil
		})
		registry := testSequenceRegistry(t)
		loop := NewLoop(enginecmd.Dispatcher{
			Registry: registry,
			Handlers: map[string]enginecmd.Handler{
				"go":   handler,
				"move": handler,
			},
		})
		aliceCh := make(chan session.Command, 8)
		bobCh := make(chan session.Command, 8)
		daveCh := make(chan session.Command, 8)
		registerTestSession(t, loop, "s1", aliceCh, "player:alice")
		registerTestSession(t, loop, "s2", bobCh, "player:bob")
		registerTestSession(t, loop, "s3", daveCh, "player:dave")

		if err := loop.HandleEvent(context.Background(), session.Event{SessionID: "s1", Kind: session.EventLine, Line: "동 가"}); err != nil {
			t.Fatal(err)
		}
		return movedActors
	}

	gotBlocked := run(true, true)
	if len(gotBlocked) != 1 || gotBlocked[0] != "player:alice" {
		t.Fatalf("blocked case movedActors = %v, want only player:alice", gotBlocked)
	}
	gotHealthyDave := run(true, false)
	if len(gotHealthyDave) != 2 || gotHealthyDave[0] != "player:alice" || gotHealthyDave[1] != "player:dave" {
		t.Fatalf("mixed case movedActors = %v, want [player:alice player:dave]", gotHealthyDave)
	}
}

func TestBoundedLegacyAndFamilyBankOverflowGuards(t *testing.T) {
	maxStr := strconv.Itoa(math.MaxInt)
	if got := parseBoundedLegacyAtol(maxStr); got != math.MaxInt {
		t.Fatalf("parseBoundedLegacyAtol(MaxInt) = %d, want %d", got, math.MaxInt)
	}
	overStr := maxStr + "999"
	if got := parseBoundedLegacyAtol(overStr); got != math.MaxInt {
		t.Fatalf("parseBoundedLegacyAtol(overflow) = %d, want clamped MaxInt %d", got, math.MaxInt)
	}
	if got := parseBoundedLegacyAtol("-123"); got != -123 {
		t.Fatalf("parseBoundedLegacyAtol(-123) = %d, want -123", got)
	}

	if gotAmt, _, ok := parseFamilyBankMoneyAmount("999999999999999999999만냥"); !ok || gotAmt != math.MaxInt {
		t.Fatalf("parseFamilyBankMoneyAmount(overflow) = (%d, %v), want clamped (%d, true)", gotAmt, ok, math.MaxInt)
	}

	world := state.NewWorld(familyBankTestWorld(t, []string{"bank", "family"}, 3, true))
	ctx := &enginecmd.Context{ActorID: "Alice"}
	huge := strconv.Itoa(math.MaxInt/10000+1) + "만냥"
	status, err := NewFamilyWithdrawHandler(world)(ctx, enginecmd.ResolvedCommand{Args: []string{huge}})
	if err != nil {
		t.Fatalf("withdraw error = %v", err)
	}
	if status != enginecmd.StatusDefault {
		t.Fatalf("status = %d, want StatusDefault", status)
	}
	if got := ctx.OutputString(); !strings.Contains(got, "잘못된 금액") && !strings.Contains(got, "그만큼의 돈이 없습니다") {
		t.Fatalf("withdraw overflow output = %q, want overflow/insufficient balance rejection", got)
	}
	if root, _ := world.Object("object:family-money-root"); root.Properties["value"] != "10" {
		t.Fatalf("family bank balance modified on overflow withdraw: %+v", root.Properties)
	}
}

func TestFileLookupsRejectPathTraversal(t *testing.T) {
	tmp := t.TempDir()

	if _, ok := confinedFilePath(tmp, "../secret"); ok {
		t.Fatal("confinedFilePath accepted ../secret")
	}
	if _, ok := pfingerPostFilePath(tmp, "../../etc/passwd"); ok {
		t.Fatal("pfingerPostFilePath accepted traversal")
	}
	if candidates := familyBankFileCandidates(tmp, "../escape", 1); len(candidates) != 0 {
		t.Fatalf("familyBankFileCandidates accepted traversal: %v", candidates)
	}

	secretPath := filepath.Join(filepath.Dir(tmp), "outside.txt")
	_ = os.WriteFile(secretPath, []byte("secret"), 0o600)
	if _, found, err := readMarriagePendingRequester(tmp, model.Player{DisplayName: "../outside.txt"}); err != nil || found {
		t.Fatalf("readMarriagePendingRequester traversed outside root: found=%v err=%v", found, err)
	}

	_, _, foundTalk, err := loadTalkFileEntry(tmp, model.Room{}, model.Creature{DisplayName: "../outside", Level: 1}, "hi")
	if err != nil || foundTalk {
		t.Fatalf("loadTalkFileEntry traversed outside root: found=%v err=%v", foundTalk, err)
	}
}

func TestUpdatePlayerStatusesClampsDexterityAndCapsVitalsOnExpiry(t *testing.T) {
	w := newMockUpdatePlyWorld()
	w.activeSessions = []ActiveSession{
		{ID: "s1", ActorID: "player:alice"},
	}
	w.sessionActors["s1"] = struct {
		creatureID model.CreatureID
		playerID   model.PlayerID
		ok         bool
	}{creatureID: "creature:alice", playerID: "player:alice", ok: true}
	w.players["player:alice"] = model.Player{
		ID:         "player:alice",
		CreatureID: "creature:alice",
		Metadata:   model.Metadata{Tags: []string{"PHASTE", "PUPDMG"}},
	}
	w.creatures["creature:alice"] = model.Creature{
		ID:         "creature:alice",
		Kind:       model.CreatureKindPlayer,
		PlayerID:   "player:alice",
		Metadata:   model.Metadata{Tags: []string{"PHASTE", "PUPDMG"}},
		Stats: map[string]int{
			"class":     model.ClassFighter,
			"level":     10,
			"dexterity": 5,
			"pDice":     1,
			"hpMax":     80,
			"hpCurrent": 80,
			"mpMax":     15,
			"mpCurrent": 15,
		},
	}
	w.SetEffectExpiration("creature:alice", "PHASTE", 900)
	w.SetEffectExpiration("creature:alice", "PUPDMG", 900)

	UpdatePlayerStatuses(w, 1000)
	updated, _ := w.Creature("creature:alice")
	if got := updated.Stats["dexterity"]; got != 1 {
		t.Fatalf("dexterity after PHASTE expiry = %d, want clamped 1", got)
	}
	if updated.Stats["hpMax"] != 30 || updated.Stats["hpCurrent"] != 30 {
		t.Fatalf("hp after PUPDMG expiry = %d/%d, want capped 30/30", updated.Stats["hpCurrent"], updated.Stats["hpMax"])
	}
	if updated.Stats["mpMax"] != 0 || updated.Stats["mpCurrent"] != 0 {
		t.Fatalf("mp after PUPDMG expiry = %d/%d, want capped 0/0", updated.Stats["mpCurrent"], updated.Stats["mpMax"])
	}
	if updated.Stats["pDice"] != 0 {
		t.Fatalf("pDice after PUPDMG expiry = %d, want clamped 0", updated.Stats["pDice"])
	}
}

func TestLoopWorldPowerAndAccurateExpiryNoRepeatedStatDrain(t *testing.T) {
	loaded := worldload.NewWorld()
	mustAddLoopRoom(t, loaded, model.Room{ID: "room:01001", DisplayName: "생명의 나무"})
	mustAddLoopPlayer(t, loaded, model.Player{
		ID:          "player:alice",
		DisplayName: "Alice",
		CreatureID:  "creature:alice",
		RoomID:      "room:01001",
	})
	mustAddLoopCreature(t, loaded, model.Creature{
		ID:          "creature:alice",
		Kind:        model.CreatureKindPlayer,
		PlayerID:    "player:alice",
		DisplayName: "Alice",
		RoomID:      "room:01001",
		Level:       5,
		Stats: map[string]int{
			"class":        model.ClassFighter,
			"level":        5,
			"strength":     23,
			"dexterity":    15,
			"constitution": 14,
			"intelligence": 5,
			"piety":        4,
			"thaco":        10,
			"hpCurrent":    100,
			"hpMax":        100,
			"mpCurrent":    50,
			"mpMax":        50,
		},
	})
	world := state.NewWorld(loaded)
	defer world.Close()

	loop := NewLoop(enginecmd.Dispatcher{Registry: testRegistry(t)}, WithWorld(world))
	cmds := make(chan session.Command, 16)
	if err := loop.RegisterSession("s1", cmds, "player:alice"); err != nil {
		t.Fatal(err)
	}

	powerCmd := enginecmd.NewPowerHandler(world, func(int, int) int { return 1 })
	accurateCmd := enginecmd.NewAccurateHandler(world, func(int, int) int { return 1 })
	ctx := &enginecmd.Context{ActorID: "player:alice"}

	if _, err := powerCmd(ctx, enginecmd.ResolvedCommand{Input: "기공집결"}); err != nil {
		t.Fatalf("powerCmd error = %v", err)
	}
	if _, err := accurateCmd(ctx, enginecmd.ResolvedCommand{Input: "일격필살"}); err != nil {
		t.Fatalf("accurateCmd error = %v", err)
	}

	// Drain initial session writes before expiry checks.
	cBefore, _ := world.Creature("creature:alice")
	if got := cBefore.Stats["strength"]; got != 26 {
		t.Fatalf("strength after power = %d, want 26", got)
	}
	if _, ok := loop.GetEffectExpiration("creature:alice", "PPOWER"); !ok {
		t.Fatal("expected Loop.GetEffectExpiration to share PPOWER expiration with state.World")
	}

	expiresPower, _ := world.GetEffectExpiration("creature:alice", "PPOWER")
	expiresAcc, _ := world.GetEffectExpiration("creature:alice", "PSLAYE")
	future := expiresPower
	if expiresAcc > future {
		future = expiresAcc
	}
	future += 10

	UpdatePlayerStatuses(loop, future)
	pAfter, _ := world.Player("player:alice")
	cAfter, _ := world.Creature("creature:alice")

	for _, tag := range []string{"PPOWER", "power", "PSLAYE", "accurate", "slayer"} {
		if hasAnyNormalizedFlag(pAfter.Metadata.Tags, tag) {
			t.Fatalf("player still has expired tag %q: %+v", tag, pAfter.Metadata.Tags)
		}
		if hasAnyNormalizedFlag(cAfter.Metadata.Tags, tag) {
			t.Fatalf("creature still has expired tag %q: %+v", tag, cAfter.Metadata.Tags)
		}
	}
	if got := cAfter.Stats["strength"]; got != 23 {
		t.Fatalf("strength after first expiry = %d, want 23", got)
	}
	thacoAfterFirst := cAfter.Stats["thaco"]

	// Subsequent ticks must not re-arm or repeatedly drain stats.
	for step := int64(1); step <= 10; step++ {
		UpdatePlayerStatuses(loop, future+step*1000)
	}
	cFinal, _ := world.Creature("creature:alice")
	if got := cFinal.Stats["strength"]; got != 23 {
		t.Fatalf("strength drained repeatedly after expiry: got %d, want 23", got)
	}
	if got := cFinal.Stats["thaco"]; got != thacoAfterFirst {
		t.Fatalf("thaco mutated repeatedly after expiry: got %d, want %d", got, thacoAfterFirst)
	}
}
