# 무한대전 (Muhan Go) 3차 12시간 배치 이슈 트래커 (`BUG_TRACKER_R3.md`)

> **캠페인 기간**: `2026-12-13 09:04 KST ~ 2026-12-13 21:04 KST` (12.0시간)  
> **운영 원칙**: 12시간 자율 플레이(`:14110~:14112`, `tmp/speedrun_v3/`, 2차 Lv 65/62/57 세이브 이어서 엔드게임 검증)와 병행하여, **실전 텔레메트리 및 레거시 C(`src/`) 대조 감사에서 발견된 모든 문제를 본 문서에 `BUG-R3-NNN` ID로 먼저 파일링한 뒤 최소 수정·단위 테스트·전체 테스트(`go test -p 1 ./cmd/... ./internal/...`)·롤링 배포까지 완료**합니다.  
> **누적 배경**: 2차 캠페인에서 31건(`#1~#31`) 수정 완료. 본 문서는 3차 배치에서 신규 발견되는 **`BUG-R3-001` 이후** 모든 이슈를 추적합니다.

---

## 요약 현황판

| 상태 | 건수 |
|---|---:|
| 🔴 OPEN | 0 |
| 🟡 IN_PROGRESS | 0 |
| ✅ FIXED (Verified) | 5 |
| **합계** | **5** |

---

## 이슈 목록

| ID | 심각도 | 분류 | 대상 파일 | 요약 | 상태 | 검증 테스트 | 배치 |
|---|---|---|---|---|---|---|---|
| **BUG-R3-001** | High | Persistence / Dirty Tracking | [creature.go](file:///workspace/muhan/internal/world/state/creature.go) | `ConsumeCreatureObjectCharge`·`awardMonsterDeathRewardsLocked`·`SetCreatureLevel`·`UpdateCreatureTags`·컨테이너/도둑질/결혼/암호 변경자 9곳이 `MarkPlayerDirty` 누락 | ✅ FIXED | `TestCreatureMutatorsMarkPlayerDirtyForFlush` | R3-Batch 1 |
| **BUG-R3-002** | High | Magic / Level Resolution | [magic_heal.go](file:///workspace/muhan/internal/engine/command/magic_heal.go), [magic_effect_teleport_summon.go](file:///workspace/muhan/internal/engine/command/magic_effect_teleport_summon.go) | `회복`·`원기회복`(및 물약)·`공간이동술`·`소환` 16곳이 `Stats["level"]` 무시하고 `Creature.Level`만 직접 조회 | ✅ FIXED | `TestMagicHealAndTeleportSummonUseStatsLevelWhenStructLevelZero`, `TestAttackDamageUnarmedFallbackUsesStatsLevel` | R3-Batch 1 |
| **BUG-R3-003** | Medium | Persistence / Magic | [teach.go](file:///workspace/muhan/internal/engine/command/teach.go) | `가르쳐`(`NewTeachHandler`)가 대상 플레이어 주문 습득 태그 갱신 후 `queueShopPlayerSave` 미호출 | ✅ FIXED | `TestTeachHandlerQueuesTargetPlayerSave` | R3-Batch 1 |
| **BUG-R3-004** | Medium | Persistence / Economy | [finish_skills.go](file:///workspace/muhan/internal/engine/command/finish_skills.go), [special_shop_commands.go](file:///workspace/muhan/internal/engine/command/special_shop_commands.go) | 복권 `긁어`(`NewScratchHandler`, 최대 10억냥) 및 소각 `태워`(`NewBurnHandlerWithRoot`, 최대 300만냥)가 `queueShopPlayerSave` 미호출 | ✅ FIXED | `TestScratchHandlerQueuesPlayerSave`, `TestBurnHandlerQueuesPlayerSave` | R3-Batch 1 |
| **BUG-R3-005** | Medium | Combat / Endgame Parity | [invincible_attack.go](file:///workspace/muhan/internal/engine/command/invincible_attack.go) | `일격필살`(`NewOneKillHandlerWithDeathFinalizer`)이 몬스터 적중 시 무기 숙련도(`addprof`, `src/command13.c:565-570`) 미지급 | ✅ FIXED | `TestOneKillHandlerAwardsWeaponProficiencyOnHit` | R3-Batch 1 |

---

## 상세 이슈 기록

### `BUG-R3-001` — `state.World` 핵심 플레이어 상태 변경자 9곳의 `MarkPlayerDirty` 누락
- **심각도**: High | **발견 시각**: `2026-12-13 09:12 KST` | **상태**: ✅ FIXED (2026-12-23 검증)
- **위치**: [creature.go](file:///workspace/muhan/internal/world/state/creature.go#L35), [creature.go](file:///workspace/muhan/internal/world/state/creature.go#L326-L367), [creature.go](file:///workspace/muhan/internal/world/state/creature.go#L636-L745), [creature.go](file:///workspace/muhan/internal/world/state/creature.go#L874), [creature.go](file:///workspace/muhan/internal/world/state/creature.go#L1089), [creature.go](file:///workspace/muhan/internal/world/state/creature.go#L1470), [creature.go](file:///workspace/muhan/internal/world/state/creature.go#L1598), [creature.go](file:///workspace/muhan/internal/world/state/creature.go#L1867-L1914)
- **원인**: `DestroyCreatureInventoryObject`와 `ApplyCreatureDamage`는 플레이어 변경 시 `w.MarkPlayerDirty`를 호출하지만, 같은 파일의 `ConsumeCreatureObjectCharge`(물약 `완치수박스`/`도력수박스`/`회복단` 및 지팡이 차감), `awardMonsterDeathRewardsLocked`(몬스터 킬 경험치·숙련도·성향 보상 — 1907행에 `_ = player` 빈 블록 방치), `SetCreatureLevel`, `UpdateCreatureTags`, `UpdateCreatureMarriageState`, `SetCreaturePasswordHash`, `StealCreatureInventoryObject`, `StoreCreatureInventoryObjectInContainer`, `TakeContainerObjectToCreatureInventory`가 `MarkPlayerDirty`를 호출하지 않음.
- **실전 영향**: 주기적 `FlushDirtyPlayersAndBanks`가 물약/지팡이 충전 차감·무피격 킬 경험치·레벨/태그/컨테이너/결혼 변경 플레이어를 dirty로 인식하지 못해 재시작 시 `완치수박스` 충전 복제 또는 경험치/상태 유실 가능.
- **검증 메모 (2026-12-23)**: 9개 변경자 전부 `MarkPlayerDirty` 호출 확인(`SetCreaturePasswordHash`는 `SetCreatureProperty` 경유). 테스트가 없던 컨테이너 넣기/꺼내기·도둑질·결혼·암호 5개를 `TestCreatureMutatorsMarkPlayerDirtyForFlush`에 추가.

### `BUG-R3-002` — 치유·공간이동·소환 마법의 `Creature.Level` 단일 필드 조회 (`Stats["level"]` 무시)
- **심각도**: High | **발견 시각**: `2026-12-13 09:11 KST` | **상태**: ✅ FIXED (2026-12-23 검증)
- **위치**: [magic_heal.go](file:///workspace/muhan/internal/engine/command/magic_heal.go#L279-L591) (14곳), [magic_effect_teleport_summon.go](file:///workspace/muhan/internal/engine/command/magic_effect_teleport_summon.go#L150), [magic_effect_teleport_summon.go](file:///workspace/muhan/internal/engine/command/magic_effect_teleport_summon.go#L335)
- **원인**: `magicEffectVigor`, `magicEffectMend`(물약 포함), `ApplyMagicTeleport`(자신 시전), `ApplyMagicSummon`(대상 방 레벨 제한 검사)가 공통 헬퍼 `attackCreatureLevel` 대신 `Creature.Level` 필드만 직접 참조함.
- **실전 영향**: `Stats["level"]`만 설정된 레거시/테스트 캐릭터에서 `회복`·`원기회복`·`회복단` 치유 주사위가 0레벨로 붕괴하고, `공간이동술`·`소환`이 방의 `minLevel`/`maxLevel` 제한을 잘못 판정함.
- **수정 범위 추가 (2026-12-23)**: 같은 유형의 직접 조회 2곳도 `attackCreatureLevel`로 통일 — 맨손 공격 기본 피해(`attack.go` `attackDamageOutcome`)와 DM `*stat` 레벨 표시(`dm_stat.go`).

### `BUG-R3-003` — `가르쳐`(`teach`) 주문 전수 시 대상 플레이어 저장 큐잉 누락
- **심각도**: Medium | **발견 시각**: `2026-12-13 09:11 KST` | **상태**: ✅ FIXED (2026-12-23 검증)
- **위치**: [teach.go](file:///workspace/muhan/internal/engine/command/teach.go#L155-L162)
- **원인**: `study.go`는 주문 연마 직후 `MarkPlayerDirty`+`QueueSave`를 호출하지만, `teach.go`는 대상 플레이어에게 주문 태그를 부여한 뒤 저장 큐에 등록하지 않음.
- **실전 영향**: 주문 전수 직후 서버 재시작 시 전수받은 주문 유실 위험.

### `BUG-R3-004` — 복권 `긁어`(`scratch`) 및 소각 `태워`(`burn`) 골드/경험치 변경 후 저장 큐잉 누락
- **심각도**: Medium | **발견 시각**: `2026-12-13 09:12 KST` | **상태**: ✅ FIXED (2026-12-23 검증)
- **위치**: [finish_skills.go](file:///workspace/muhan/internal/engine/command/finish_skills.go#L98-L160), [special_shop_commands.go](file:///workspace/muhan/internal/engine/command/special_shop_commands.go#L101-L134)
- **원인**: 최대 10억 냥 당첨(`scratch`) 및 최대 300만 냥+30만 XP 잭팟(`burn`)을 지급하고 아이템을 파괴한 직후 `queueShopPlayerSave`를 호출하지 않음(바로 아래 `NewMonsterPurchaseHandler`는 호출).
- **실전 영향**: 고액 당첨/소각 직후 서버 재시작 시 당첨금·아이템 파괴 영속화 누락 위험.

### `BUG-R3-005` — `일격필살`(`one_kill`) 몬스터 적중 시 무기 숙련도(`addprof`) 미지급
- **심각도**: Medium | **발견 시각**: `2026-12-13 09:10 KST` | **상태**: ✅ FIXED (2026-12-23 검증)
- **위치**: [invincible_attack.go](file:///workspace/muhan/internal/engine/command/invincible_attack.go#L241-L258) | **레거시 C**: `src/command13.c:565-570`
- **원인**: 원본 C `one_kill`은 적중 시 `ply_ptr->proficiency[p] += addprof`로 무기 숙련도를 지급하지만, Go `NewOneKillHandlerWithDeathFinalizer`에는 `incrementWeaponProficiency` 호출이 누락됨.
- **실전 영향**: 무적/초인/불사 플레이어의 핵심 주력기 `일격필살` 사용 시 무기 숙련도 성장이 0으로 누락됨.
