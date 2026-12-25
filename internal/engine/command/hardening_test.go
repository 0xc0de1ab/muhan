package command

import (
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/0xc0de1ab/muhan/internal/persist/legacykr"
	"github.com/0xc0de1ab/muhan/internal/world/model"
	"github.com/0xc0de1ab/muhan/internal/world/state"
)

type spyBoardLockWorld struct {
	*state.World
	lockCalls int
}

func (w *spyBoardLockWorld) WithBoardFileLock(fn func() error) error {
	w.lockCalls++
	return fn()
}

type spyPersistOrderWorld struct {
	*state.World
	root  string
	order []string
}

func (w *spyPersistOrderWorld) DBRoot() string {
	return w.root
}

func (w *spyPersistOrderWorld) SaveRoomObjects(model.RoomID) error {
	w.order = append(w.order, "room")
	return nil
}

func (w *spyPersistOrderWorld) SavePlayer(model.PlayerID) error {
	w.order = append(w.order, "player")
	return nil
}

type spyDBRootWorld struct {
	root string
}

func (w spyDBRootWorld) DBRoot() string {
	return w.root
}

func TestHardeningUseFloorWandPreservesAndSpendsCharges(t *testing.T) {
	withAttackRolls(t, 100, 100)
	loaded := useWorld(t)
	proto := loaded.ObjectPrototypes["prototype:floor-device"]
	proto.Kind = model.ObjectKindWand
	proto.Metadata.Tags = []string{"useFromFloor"}
	proto.Properties = map[string]string{"magicPower": "3", "shotsCurrent": "2"}
	loaded.ObjectPrototypes[proto.ID] = proto
	device := loaded.Objects["object:floor-device"]
	device.Properties = map[string]string{"magicPower": "3", "shotsCurrent": "2"}
	loaded.Objects[device.ID] = device

	runtime := state.NewWorld(loaded)
	defer runtime.Close()
	dispatcher := useDispatcher(t, runtime)

	ctx := &Context{ActorID: "player:alice"}
	if _, err := dispatcher.DispatchLine(ctx, "바닥장치 사용"); err != nil {
		t.Fatalf("floor wand use error = %v", err)
	}
	device, _ = runtime.Object("object:floor-device")
	if got := device.Properties["shotsCurrent"]; got != "1" {
		t.Fatalf("shotsCurrent after floor wand use = %q, want 1", got)
	}

	room := loaded.Rooms["room:plaza"]
	room.Metadata.Tags = append(room.Metadata.Tags, "noMagic")
	loaded.Rooms[room.ID] = room
	noMagicWorld := state.NewWorld(loaded)
	defer noMagicWorld.Close()
	noMagicWorld.SetObjectProperty("object:floor-device", "shotsCurrent", "1")
	player, _ := noMagicWorld.Player("player:alice")
	creature, _ := noMagicWorld.Creature("creature:alice")
	roomNow, _ := noMagicWorld.Room("room:plaza")
	objNow, _ := noMagicWorld.Object("object:floor-device")

	blockedCtx := &Context{ActorID: "player:alice"}
	if _, err := useFloorWand(blockedCtx, noMagicWorld, player, creature, roomNow, objNow, ResolvedCommand{Args: []string{"바닥장치"}}); err != nil {
		t.Fatalf("useFloorWand(noMagic) error = %v", err)
	}
	if !strings.Contains(blockedCtx.OutputString(), "아무런 일도 일어나지 않습니다.") {
		t.Fatalf("blocked output = %q, want noMagic rejection", blockedCtx.OutputString())
	}
	objAfter, _ := noMagicWorld.Object("object:floor-device")
	if got := objAfter.Properties["shotsCurrent"]; got != "1" {
		t.Fatalf("shotsCurrent after blocked noMagic use = %q, want preserved 1", got)
	}
}

func TestHardeningWearAllEquipsInventoryArmor(t *testing.T) {
	loaded := useWorld(t)
	runtime := state.NewWorld(loaded)
	defer runtime.Close()

	creature, _ := runtime.Creature("creature:alice")
	ctx := &Context{ActorID: "player:alice"}
	if _, err := wearAll(ctx, runtime, creature); err != nil {
		t.Fatalf("wearAll() error = %v", err)
	}
	if !strings.Contains(ctx.OutputString(), "입을 수 있는 장비를 모두 입었습니다.") {
		t.Fatalf("output = %q, want wearAll confirmation", ctx.OutputString())
	}
	updated, _ := runtime.Creature("creature:alice")
	if got := updated.Equipment["body"]; got != "object:armor" {
		t.Fatalf("body slot = %q, want object:armor", got)
	}
}

func TestHardeningLegacyAtoiPrefixOverflowClamps(t *testing.T) {
	if got := legacyAtoiPrefix("99999999999999999999999"); got != math.MaxInt {
		t.Fatalf("positive overflow = %d, want math.MaxInt (%d)", got, math.MaxInt)
	}
	if got := legacyAtoiPrefix("-99999999999999999999999"); got != math.MinInt+1 {
		t.Fatalf("negative overflow = %d, want math.MinInt+1 (%d)", got, math.MinInt+1)
	}
}

func TestHardeningReadSpouseNameTraversalAndEUCKR(t *testing.T) {
	root := t.TempDir()
	marriageDir := filepath.Join(root, "player", "marriage")
	if err := os.MkdirAll(marriageDir, 0o700); err != nil {
		t.Fatal(err)
	}
	encodedSpouse, err := legacykr.EncodeEUCKR("배우자")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(marriageDir, "alice"), encodedSpouse, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(marriageDir), "escape"), []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := readSpouseName(root, "../escape"); err == nil {
		t.Fatal("readSpouseName(../escape) succeeded, want traversal rejection")
	}
	spouse, err := readSpouseName(root, "player:alice")
	if err != nil {
		t.Fatalf("readSpouseName(alice) error = %v", err)
	}
	if spouse != "배우자" {
		t.Fatalf("spouse = %q, want 배우자", spouse)
	}
}

func TestHardeningShopBuyEnforcesLimitNegativePriceAndWeightOverflow(t *testing.T) {
	t.Run("200 item held limit", func(t *testing.T) {
		loaded := shopBuyWorld(t, true, 100000)
		shopTestFillInventoryAndEquip(t, loaded, 199)
		world := state.NewWorld(loaded)
		defer world.Close()

		ctx := &Context{ActorID: "player:alice"}
		if _, err := NewShopBuyHandler(world)(ctx, ResolvedCommand{Args: []string{"목검"}}); err != nil {
			t.Fatalf("buy error = %v", err)
		}
		if got := ctx.OutputString(); got != "당신은 더이상 가질 수 없습니다." {
			t.Fatalf("output = %q, want 200-item capacity rejection", got)
		}
		alice, _ := world.Creature("creature:alice")
		if got := alice.Stats["gold"]; got != 100000 {
			t.Fatalf("gold = %d, want unchanged 100000", got)
		}
	})

	t.Run("negative price", func(t *testing.T) {
		loaded := shopBuyWorld(t, true, 1000)
		proto := loaded.ObjectPrototypes["prototype:sword"]
		proto.Properties["value"] = "-50"
		loaded.ObjectPrototypes[proto.ID] = proto
		world := state.NewWorld(loaded)
		defer world.Close()

		ctx := &Context{ActorID: "player:alice"}
		if _, err := NewShopBuyHandler(world)(ctx, ResolvedCommand{Args: []string{"목검"}}); err != nil {
			t.Fatalf("buy error = %v", err)
		}
		if got := ctx.OutputString(); got != "살 수 없는 물건입니다." {
			t.Fatalf("output = %q, want negative price rejection", got)
		}
		alice, _ := world.Creature("creature:alice")
		if got := alice.Stats["gold"]; got != 1000 {
			t.Fatalf("gold = %d, want unchanged 1000", got)
		}
	})

	t.Run("weight integer overflow", func(t *testing.T) {
		loaded := shopBuyWorld(t, true, 100000)
		shopTestFillInventoryAndEquip(t, loaded, 1)
		fillerProto := loaded.ObjectPrototypes["prototype:filler"]
		fillerProto.Properties = map[string]string{"weight": "10"}
		loaded.ObjectPrototypes[fillerProto.ID] = fillerProto
		swordProto := loaded.ObjectPrototypes["prototype:sword"]
		swordProto.Properties["weight"] = strconv.Itoa(math.MaxInt)
		loaded.ObjectPrototypes[swordProto.ID] = swordProto
		world := state.NewWorld(loaded)
		defer world.Close()

		ctx := &Context{ActorID: "player:alice"}
		if _, err := NewShopBuyHandler(world)(ctx, ResolvedCommand{Args: []string{"목검"}}); err != nil {
			t.Fatalf("buy error = %v", err)
		}
		if got := ctx.OutputString(); got != "당신은 더이상 가질 수 없습니다." {
			t.Fatalf("output = %q, want weight overflow rejection", got)
		}
		alice, _ := world.Creature("creature:alice")
		if got := alice.Stats["gold"]; got != 100000 {
			t.Fatalf("gold = %d, want unchanged 100000", got)
		}
	})
}

func TestHardeningFileAliasStoreRejectsPathTraversal(t *testing.T) {
	tmp := t.TempDir()
	loaded := emptyInventoryWorld(t)
	world := state.NewWorld(loaded)
	defer world.Close()
	store := NewFileAliasStore(tmp, world)

	if _, err := store.ListAliases("../../etc/passwd"); err == nil {
		t.Fatal("ListAliases accepted path traversal")
	}
	if err := store.SaveAliases("../escape", []PlayerAlias{{Alias: "a", Process: "b"}}); err == nil {
		t.Fatal("SaveAliases accepted path traversal")
	}
	if err := store.DeleteAliases("../escape"); err == nil {
		t.Fatal("DeleteAliases accepted path traversal")
	}
}

func TestHardeningBoardUsesWithBoardFileLock(t *testing.T) {
	root := boardTestRoot(t)
	world := state.NewWorld(boardTestWorld(t, true))
	defer world.Close()
	spy := &spyBoardLockWorld{World: world}

	if _, err := loadBoardWithWorld(spy, root, "info"); err != nil {
		t.Fatalf("loadBoardWithWorld() error = %v", err)
	}
	if _, err := appendBoardPostWithWorld(spy, root, "info", "Alice", "제목", []string{"내용"}, time.Now()); err != nil {
		t.Fatalf("appendBoardPostWithWorld() error = %v", err)
	}
	if _, err := incrementBoardPostReadCountWithWorld(spy, root, "info", 1, "Alice"); err != nil {
		t.Fatalf("incrementBoardPostReadCountWithWorld() error = %v", err)
	}
	if _, err := toggleBoardPostDeletedWithWorld(spy, root, "info", 1, "Alice", model.ClassDM); err != nil {
		t.Fatalf("toggleBoardPostDeletedWithWorld() error = %v", err)
	}
	if spy.lockCalls != 4 {
		t.Fatalf("WithBoardFileLock calls = %d, want 4", spy.lockCalls)
	}
}

func TestHardeningGetAndDropPersistOrder(t *testing.T) {
	loaded := emptyInventoryWorld(t)
	world := state.NewWorld(loaded)
	defer world.Close()
	spy := &spyPersistOrderWorld{World: world, root: t.TempDir()}

	persistGetFloorAndPlayer(spy, "room:arena", "player:alice")
	if got := strings.Join(spy.order, ","); got != "room,player" {
		t.Fatalf("get persist order = %q, want room,player", got)
	}

	spy.order = nil
	persistDropPlayerAndFloor(spy, "player:alice", "room:arena")
	if got := strings.Join(spy.order, ","); got != "player,room" {
		t.Fatalf("drop persist order = %q, want player,room", got)
	}
}

func TestHardeningBashPvPGatesAndFatalDeath(t *testing.T) {
	withAttackRolls(t, 1, 20, 5)
	loaded := bashWorld(t, model.ClassFighter)
	for _, id := range []model.PlayerID{"player:alice", "player:bob"} {
		p := loaded.Players[id]
		p.Metadata.Tags = append(p.Metadata.Tags, "PCHAOS")
		loaded.Players[id] = p
	}
	for _, id := range []model.CreatureID{"creature:alice", "creature:bob"} {
		c := loaded.Creatures[id]
		c.Metadata.Tags = append(c.Metadata.Tags, "PCHAOS")
		loaded.Creatures[id] = c
	}
	room := loaded.Rooms["room:arena"]
	room.Metadata.Tags = append(room.Metadata.Tags, "RNOKIL")
	loaded.Rooms[room.ID] = room
	noKillWorld := state.NewWorld(loaded)
	defer noKillWorld.Close()

	noKillCtx := &Context{ActorID: "player:alice"}
	if _, err := NewBashHandler(noKillWorld)(noKillCtx, ResolvedCommand{Args: []string{"Bob"}}); err != nil {
		t.Fatalf("RNOKIL bash error = %v", err)
	}
	if !strings.Contains(noKillCtx.OutputString(), "이 방에서는 싸울 수 없습니다.") {
		t.Fatalf("RNOKIL output = %q, want combat gate denial", noKillCtx.OutputString())
	}

	lethalLoaded := bashWorld(t, model.ClassFighter)
	for _, id := range []model.PlayerID{"player:alice", "player:bob"} {
		p := lethalLoaded.Players[id]
		p.Metadata.Tags = append(p.Metadata.Tags, "PCHAOS")
		lethalLoaded.Players[id] = p
	}
	for _, id := range []model.CreatureID{"creature:alice", "creature:bob"} {
		c := lethalLoaded.Creatures[id]
		c.Metadata.Tags = append(c.Metadata.Tags, "PCHAOS")
		lethalLoaded.Creatures[id] = c
	}
	bob := lethalLoaded.Creatures["creature:bob"]
	bob.Level = 1
	bob.Stats["level"] = 1
	bob.Stats["class"] = model.ClassBulsa
	bob.Stats["hpCurrent"] = 1
	lethalLoaded.Creatures[bob.ID] = bob
	lethalWorld := state.NewWorld(lethalLoaded)
	lethalWorld.SetDBRoot(t.TempDir())
	defer lethalWorld.Close()

	lethalCtx := &Context{ActorID: "player:alice"}
	if _, err := NewBashHandler(lethalWorld)(lethalCtx, ResolvedCommand{Args: []string{"Bob"}}); err != nil {
		t.Fatalf("lethal bash error = %v", err)
	}
	bobAfter, _ := lethalWorld.Creature("creature:bob")
	if bobAfter.RoomID != "room:1008" || bobAfter.Stats["hpCurrent"] <= 0 {
		t.Fatalf("bob room/hp = %q/%d (out=%q), want PlayerDeath move to room:1008 and restored HP", bobAfter.RoomID, bobAfter.Stats["hpCurrent"], lethalCtx.OutputString())
	}
}

func TestHardeningScratchLosingTicketClampsExpAndTriggersPlayerDeath(t *testing.T) {
	withAttackRolls(t, 2, 2, 2, 2, 2)
	loaded := finishSkillsWorld(t)
	alice := loaded.Creatures["creature:alice"]
	alice.Level = 1
	alice.Stats["level"] = 1
	alice.Stats["experience"] = 2
	alice.Stats["hpCurrent"] = 1
	loaded.Creatures[alice.ID] = alice
	world := state.NewWorld(loaded)
	world.SetDBRoot(t.TempDir())
	defer world.Close()

	ctx := &Context{ActorID: "player:alice"}
	if _, err := NewScratchHandler(world)(ctx, ResolvedCommand{Args: []string{"복권"}, Values: []int64{1}}); err != nil {
		t.Fatalf("scratch error = %v", err)
	}
	out := ctx.OutputString()
	if !strings.Contains(out, "꽝~~ 입니다.") || !strings.Contains(out, "당신은 죽으면서 몇가지 물건을 떨어뜨렸습니다.") {
		t.Fatalf("output = %q, want loss message and PlayerDeath drop notice", out)
	}
	aliceAfter, _ := world.Creature("creature:alice")
	if got := aliceAfter.Stats["experience"]; got != 0 {
		t.Fatalf("experience = %d, want clamped 0", got)
	}
	if aliceAfter.RoomID != "room:1008" {
		t.Fatalf("alice room = %q, want room:1008 after PlayerDeath", aliceAfter.RoomID)
	}
}

func TestHardeningAttackMultiRoundRefreshesBrokenWield(t *testing.T) {
	// Roll 0 pins extra PUPDMG swing; swing 0: hit 30, crit 1 (<=1), mult 3, shatter 50.
	// Swing 1: hit 30, crit 100, fumble 100.
	withAttackRolls(t, 0, 30, 1, 3, 50, 30, 100, 100)
	loaded := attackTestWorld(t)
	alice := loaded.Creatures["creature:alice"]
	alice.Level = 128
	alice.Stats["class"] = model.ClassInvincible
	alice.Stats["level"] = 128
	alice.Metadata.Tags = append(alice.Metadata.Tags, "PUPDMG")
	alice.Stats["proficiency/1"] = 1024
	loaded.Creatures[alice.ID] = alice
	goblin := loaded.Creatures["creature:goblin-1"]
	goblin.Stats["hpCurrent"] = 200
	goblin.Stats["hpMax"] = 200
	loaded.Creatures[goblin.ID] = goblin
	swordProto := loaded.ObjectPrototypes["prototype:sword"]
	swordProto.Properties = map[string]string{"pDice": "20", "type": "1", "OALCRT": "1"}
	loaded.ObjectPrototypes[swordProto.ID] = swordProto

	world := state.NewWorld(loaded)
	defer world.Close()
	dispatcher := attackTestDispatcher(t, world)

	ctx := &Context{ActorID: "player:alice"}
	if _, err := dispatcher.DispatchLine(ctx, "고블린 때려"); err != nil {
		t.Fatalf("DispatchLine() error = %v", err)
	}
	// Swing 0 deals (20+2)*3 = 66 and destroys sword; swing 1 re-fetches actor and deals unarmed 128 (ClassInvincible level 128).
	goblinAfter, _ := world.Creature("creature:goblin-1")
	if got, want := goblinAfter.Stats["hpCurrent"], 6; got != want {
		t.Fatalf("goblin hp = %d (out=%q), want %d (66 crit + 128 unarmed after wield shatter)", got, ctx.OutputString(), want)
	}
	aliceAfter, _ := world.Creature("creature:alice")
	if aliceAfter.Equipment["wield"] != "" {
		t.Fatalf("alice wield after shatter = %q, want empty", aliceAfter.Equipment["wield"])
	}
}

func TestHardeningMagicDamageLethalPvPTriggersPlayerDeath(t *testing.T) {
	useSpellFailRoll(t, 0)
	world, _ := mockCastWorld(t)
	world.SetDBRoot(t.TempDir())
	_ = world.SetCreatureStat("creature:alice", "mpCurrent", 100)
	_ = world.SetCreatureStat("creature:bob", "hpCurrent", 1)
	_, _ = world.UpdateCreatureTags("creature:alice", []string{"PCHAOS", "SHURTS"}, nil)
	_, _ = world.UpdateCreatureTags("creature:bob", []string{"PCHAOS"}, nil)

	ctx := &Context{ActorID: "player:alice"}
	if _, err := NewCastHandler(world, nil)(ctx, ResolvedCommand{CmdName: "cast", Args: []string{"삭풍", "Bob"}}); err != nil {
		t.Fatalf("cast error = %v", err)
	}
	bob, _ := world.Creature("creature:bob")
	if bob.RoomID != "room:1008" || bob.Stats["hpCurrent"] <= 0 {
		t.Fatalf("bob room/hp = %q/%d (out=%q), want PlayerDeath move to room:1008 and restored HP", bob.RoomID, bob.Stats["hpCurrent"], ctx.OutputString())
	}
}

func TestHardeningApplyMagicSummonWandFailureZeroMP(t *testing.T) {
	withAttackRolls(t, 1)
	loaded := emptyInventoryWorld(t)
	alice := loaded.Creatures["creature:alice"]
	alice.Stats = map[string]int{"mpCurrent": 60}
	loaded.Creatures[alice.ID] = alice
	world := state.NewWorld(loaded)
	defer world.Close()

	ctx := &Context{ActorID: "player:alice"}
	wand := model.ObjectInstance{ID: "object:wand", Properties: map[string]string{"type": "8"}}
	success, err := ApplyMagicSummon(ctx, world, alice, wand, ResolvedCommand{Args: []string{"소환", "Bob"}})
	if err != nil {
		t.Fatalf("ApplyMagicSummon() error = %v", err)
	}
	if success || !strings.Contains(ctx.OutputString(), "소환에 실패를 하였습니다.") {
		t.Fatalf("success/output = %v/%q, want failure", success, ctx.OutputString())
	}
	aliceAfter, _ := world.Creature("creature:alice")
	if got := aliceAfter.Stats["mpCurrent"]; got != 60 {
		t.Fatalf("mpCurrent after wand summon failure = %d, want unchanged 60", got)
	}
}

func TestHardeningApplyMagicTeleportTargetLevelAndGates(t *testing.T) {
	setup := func(chaos, noKill bool) (*state.World, model.Creature) {
		loaded := emptyInventoryWorld(t)
		srcTags := []string{"RNOTEL"}
		if noKill {
			srcTags = append(srcTags, "RNOKIL")
		}
		mustAddLookRoom(t, loaded, model.Room{
			ID:          "room:source",
			DisplayName: "시작방",
			PlayerIDs:   []model.PlayerID{"player:alice", "player:bob"},
			Metadata:    model.Metadata{Tags: srcTags},
		})
		mustAddLookRoom(t, loaded, model.Room{
			ID:          "room:high",
			DisplayName: "고레벨방",
			Properties:  map[string]string{"minLevel": "20"},
		})
		mustAddLookRoom(t, loaded, model.Room{
			ID:          "room:low",
			DisplayName: "저레벨방",
			Properties:  map[string]string{"minLevel": "1"},
		})
		var tags []string
		if chaos {
			tags = []string{"PCHAOS"}
		}
		pA := loaded.Players["player:alice"]
		pA.RoomID = "room:source"
		pA.Metadata.Tags = tags
		loaded.Players[pA.ID] = pA
		cA := loaded.Creatures["creature:alice"]
		cA.RoomID = "room:source"
		cA.Level = 50
		cA.Stats = map[string]int{"level": 50, "mpCurrent": 60}
		cA.Metadata.Tags = tags
		loaded.Creatures[cA.ID] = cA
		mustAddLookPlayer(t, loaded, model.Player{
			ID: "player:bob", DisplayName: "밥", RoomID: "room:source", CreatureID: "creature:bob", Metadata: model.Metadata{Tags: tags},
		})
		mustAddLookCreature(t, loaded, model.Creature{
			ID: "creature:bob", Kind: model.CreatureKindPlayer, DisplayName: "밥", RoomID: "room:source", PlayerID: "player:bob", Level: 5, Metadata: model.Metadata{Tags: tags},
		})
		return state.NewWorld(loaded), cA
	}

	peaceWorld, peaceAlice := setup(false, false)
	defer peaceWorld.Close()
	peaceCtx := &Context{ActorID: "player:alice"}
	if success, err := ApplyMagicTeleport(peaceCtx, peaceWorld, peaceAlice, model.ObjectInstance{}, ResolvedCommand{Args: []string{"공간이동", "밥"}}); err != nil || success {
		t.Fatalf("peaceful teleport = (%v, %v), want rejection", success, err)
	}
	if !strings.Contains(peaceCtx.OutputString(), "미안하지만 당신은 선합니다.") {
		t.Fatalf("peaceful output = %q, want chaos gate rejection", peaceCtx.OutputString())
	}

	noKillWorld, noKillAlice := setup(true, true)
	defer noKillWorld.Close()
	noKillCtx := &Context{ActorID: "player:alice"}
	if success, err := ApplyMagicTeleport(noKillCtx, noKillWorld, noKillAlice, model.ObjectInstance{}, ResolvedCommand{Args: []string{"공간이동", "밥"}}); err != nil || success {
		t.Fatalf("RNOKIL teleport = (%v, %v), want rejection", success, err)
	}
	if !strings.Contains(noKillCtx.OutputString(), "전투가 금지되있습니다") {
		t.Fatalf("RNOKIL output = %q, want noKill gate rejection", noKillCtx.OutputString())
	}

	validWorld, validAlice := setup(true, false)
	defer validWorld.Close()
	validCtx := &Context{ActorID: "player:alice"}
	if success, err := ApplyMagicTeleport(validCtx, validWorld, validAlice, model.ObjectInstance{}, ResolvedCommand{Args: []string{"공간이동", "밥"}}); err != nil || !success {
		t.Fatalf("valid teleport = (%v, %v), want success", success, err)
	}
	bobAfter, _ := validWorld.Player("player:bob")
	if bobAfter.RoomID != "room:low" {
		t.Fatalf("bob room = %q, want room:low (target level 5 must not enter minLevel 20 room:high)", bobAfter.RoomID)
	}
}

func TestHardeningInvinceTrainConfirmRevalidatesState(t *testing.T) {
	world := state.NewWorld(trainWorld(t, []string{"train", "trainingBit5", "trainingBit6"}, model.ClassInvincible, 100, 1000000, 0))
	defer world.Close()

	var pending PendingLineHandler
	ctx := invinceTrainPendingContext(&pending)
	status, err := NewInvinceTrainHandler(world)(ctx, ResolvedCommand{})
	if err != nil || status != StatusDoPrompt || pending == nil {
		t.Fatalf("initial status/pending/err = %d/%v/%v, want prompt", status, pending != nil, err)
	}

	if err := world.SetCreatureStat("creature:alice", "experience", 100); err != nil {
		t.Fatal(err)
	}
	answerCtx := invinceTrainPendingContext(&pending)
	status, err = pending(answerCtx, "예")
	if err != nil {
		t.Fatalf("confirm error = %v", err)
	}
	if status != StatusDefault || !strings.Contains(answerCtx.OutputString(), "경험치 100만이 필요합니다.") {
		t.Fatalf("confirm status/output = %d/%q, want revalidation rejection", status, answerCtx.OutputString())
	}
	alice, _ := world.Creature("creature:alice")
	if hasAnyNormalizedFlag(alice.Metadata.Tags, "SFIGHTER") || alice.Stats["experience"] != 100 {
		t.Fatalf("alice mutated despite failed revalidation: tags=%v exp=%d", alice.Metadata.Tags, alice.Stats["experience"])
	}
}

func TestHardeningApplyClassChangeLevelDownClampsAndDeducts20MP(t *testing.T) {
	room := model.Room{ID: "room:town", DisplayName: "Town"}
	loaded := craftingClassWorldWithTags(t, room, model.ClassFighter, 0, []string{"PUPDMG"})
	creature := loaded.Creatures["creature:alice"]
	creature.Level = 12
	creature.Metadata.Tags = append(creature.Metadata.Tags, "PUPDMG")
	creature.Stats["level"] = 12
	creature.Stats["hpMax"] = 60
	creature.Stats["hpCurrent"] = 60
	creature.Stats["mpMax"] = 25
	creature.Stats["mpCurrent"] = 25
	creature.Stats["pDice"] = 1
	creature.Stats["strength"] = 1
	creature.Stats["dexterity"] = 1
	creature.Stats["constitution"] = 1
	creature.Stats["intelligence"] = 1
	creature.Stats["piety"] = 1
	loaded.Creatures[creature.ID] = creature
	world := state.NewWorld(loaded)
	defer world.Close()

	player, _ := world.Player("player:alice")
	if err := applyClassChangeLevelDown(world, world, player, creature, model.ClassFighter, 0); err != nil {
		t.Fatalf("applyClassChangeLevelDown() error = %v", err)
	}
	updated, _ := world.Creature("creature:alice")
	for _, key := range []string{"strength", "dexterity", "constitution", "intelligence", "piety"} {
		if updated.Stats[key] < 1 {
			t.Fatalf("%s = %d, want >= 1", key, updated.Stats[key])
		}
	}
	if updated.Stats["hpMax"] < 1 || updated.Stats["hpCurrent"] > updated.Stats["hpMax"] {
		t.Fatalf("hp invalid: %d/%d", updated.Stats["hpCurrent"], updated.Stats["hpMax"])
	}
	if updated.Stats["mpMax"] < 0 || updated.Stats["mpCurrent"] < 0 || updated.Stats["mpCurrent"] > updated.Stats["mpMax"] {
		t.Fatalf("mp invalid: %d/%d", updated.Stats["mpCurrent"], updated.Stats["mpMax"])
	}
	if updated.Stats["pDice"] < 0 {
		t.Fatalf("pDice = %d, want >= 0", updated.Stats["pDice"])
	}

	loaded2 := craftingClassWorldWithTags(t, room, model.ClassFighter, 0, []string{"PUPDMG"})
	c2 := loaded2.Creatures["creature:alice"]
	c2.Level = 13
	c2.Metadata.Tags = append(c2.Metadata.Tags, "PUPDMG")
	c2.Stats["level"] = 13
	c2.Stats["hpMax"] = 200
	c2.Stats["hpCurrent"] = 200
	c2.Stats["mpMax"] = 100
	c2.Stats["mpCurrent"] = 100
	c2.Stats["pDice"] = 5
	loaded2.Creatures[c2.ID] = c2
	world2 := state.NewWorld(loaded2)
	defer world2.Close()
	p2, _ := world2.Player("player:alice")
	if err := applyClassChangeLevelDown(world2, world2, p2, c2, model.ClassFighter, legacyNeededExperience[10]); err != nil {
		t.Fatalf("applyClassChangeLevelDown() single step error = %v", err)
	}
	u2, _ := world2.Creature("creature:alice")
	if got := u2.Stats["mpMax"]; got != 80 {
		t.Fatalf("mpMax after pre-Invincible PUPDMG clear = %d, want 80 (-20, not -50)", got)
	}
}

func TestHardeningMagicEffectTrackLocateUsesDBRootWithoutHardcodedWorkspacePath(t *testing.T) {
	prevOverride := LegacyDataRootOverride
	LegacyDataRootOverride = ""
	defer func() { LegacyDataRootOverride = prevOverride }()

	tmpCwd := t.TempDir()
	prevCwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(tmpCwd); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(prevCwd) }()

	if got := findLegacyDataRoot(nil); got != "." {
		t.Fatalf("findLegacyDataRoot(nil) = %q, want \".\" (never hardcoded repo path)", got)
	}
	customRoot := filepath.Join(tmpCwd, "db")
	if got := findLegacyDataRoot(spyDBRootWorld{root: customRoot}); got != customRoot {
		t.Fatalf("findLegacyDataRoot(dbRoot) = %q, want %q", got, customRoot)
	}
}
