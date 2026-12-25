# 무한대전 (Muhan Go) 최단 시간 최고 레벨 달성 공략집

> **1차 실험**: 2026-12-02 02:12 ~ 15:54 KST (**13시간 42분**, 무개조 서버 `:14000~:14004`, 알고리즘 `v1.0 → v3.3`, 솔로 최고 **Lv 48** / 파티 **Lv 36**)  
> **2차 실험 (병행 캠페인)**: 2026-12-06 13:50 ~ 2026-12-07 01:50 KST (**12.0시간 완주**, 격리 서버 `:14100~:14102`, Go 서버 레거시 C 패리티 버그 **31건 수정·단위 테스트 통과** + 알고리즘 `v4.0 → v4.11` 고도화, 최종 솔로 권법가 **Lv 65 (1,696,332 XP)** / 솔로 검사 **Lv 62 (1,143,941 XP, 12h 3사망)** / 4인 파티 **Lv 57 (1,366,240 XP)**, `v4.11` 15방 울트라 팩토리 **0사망 · 최대 8,176 XP/min** 실증!)  
> **실험 환경**: 순수 일반 플레이어 TCP 접속으로만 자율 플레이 (DM 명령어·세이브 변조·치트 **0건**; Go 서버 수정은 레거시 C `src/` 원형 패리티 복원 및 실전 버그 수정만 수행).  
> **문서 상태**: ✅ **2차 12시간 캠페인 최종 완결 (`2026-12-07 01:50 KST`)**

---

## 목차
1. [최고 레벨 및 승급 체계 (Go 서버 코드 검증 기준)](#1-최고-레벨-및-승급-체계-go-서버-코드-검증-기준)
2. [스피드런 핵심 메커니즘 (코드 + 실전 검증)](#2-스피드런-핵심-메커니즘-코드--실전-검증)
3. [최적 캐릭터 빌드 및 파티 구성](#3-최적-캐릭터-빌드-및-파티-구성)
4. [구간별 최단 루트 · 쇼핑 · 명령어 완벽 로드맵 (Phase 0 → Phase 5)](#4-구간별-최단-루트--쇼핑--명령어-완벽-로드맵-phase-0--phase-5)
5. [13시간+ 실전 자율 플레이 최종 벤치마크 및 최단 도달 시간 추정](#5-13시간-실전-자율-플레이-최종-벤치마크-및-최단-도달-시간-추정)
6. [실전에서 발견한 치명적 함정 · 사망 패턴 · 알고리즘 진화 기록 (`v1.0 → v3.3`)](#6-실전에서-발견한-치명적-함정--사망-패턴--알고리즘-진화-기록-v10--v33)
7. [24시간 연속 런 (2026-12-02 ~ 2026-12-03)](#7-24시간-연속-런-2026-12-02-2319-kst--2026-12-03-2319-kst)
8. [2차 12시간 자율 플레이 및 Go 서버 버그 수정 병행 기록 (2026-12-06 ~ 2026-12-07)](#8-2차-12시간-자율-플레이-및-go-서버-버그-수정-병행-기록-2026-12-06-1350--2026-12-07-0150-kst)

---

## 1. 최고 레벨 및 승급 체계 (Go 서버 코드 검증 기준)

[train.go](file:///workspace/muhan/internal/engine/command/train.go), [invince_train.go](file:///workspace/muhan/internal/engine/command/invince_train.go), [advancement.go](file:///workspace/muhan/internal/engine/command/advancement.go) 전수 분석으로 확인한 실제 최고 레벨 도달 사다리입니다.

| 단계 | 직업 (Class ID) | 레벨 범위 | 필요 누적 경험치 (`legacyNeededExperience`) | 수련비 합계 (냥) | 승급 조건 및 특징 |
|---|---|---|---|---|---|
| **1단계** | 기본 8직업 (1~8) | Lv 1 → **Lv 100** | **11,384,959** | 9,093,231 (99회 수련) + 569,247 (승급) = **9,662,478냥** | Lv 100 `수련` 시 **무적** 승급 (Lv 2 리셋, 0 XP, 원 직업 `무적수련` 1개 자동 보유) |
| **2단계** | **무적** (9) | Lv 2 → **Lv 127** | **100,000,000** + `무적수련` 7종 **28,000,000** | 59,661,624 (125회 수련) + 5,000,000 (승급) = **64,661,624냥** | 나머지 7개 직업 수련장에서 `무적수련` 완료 후 Lv 127 `수련` 시 **초인** 승급 |
| **3단계** | **초인** (10) | **Lv 127** (고정) | 100,000,000+ (능력치 `향상`당 300만 XP 소비) | `향상` 회당 **300만 냥** | HP 800 / MP 600 시작 → `향상`으로 **HP 3,000 / MP 2,000 / 5스탯 45** 도달 |
| **4단계** | **불사** (11) | **Lv 127** (고정) | **100,000,000** (초인 올스탯 완료 후) | **5,000,000냥** | ✅ **Go 서버 버그 수정 완료 (`2026-12-06`)**: [social.go](file:///workspace/muhan/internal/engine/game/social.go) `접속자(who)`에 원본 C `command5.c:434-456`의 `YELLOWI` / `TRAINBUL` 부여 로직을 이식하여 **`초인 Lv 127`(HP 3000/MP 2000/5스탯 45) → `접속자` → `수련`으로 `불사`(HP 3500/MP 2500/5d5+5) 승급 가능**! |

### 핵심 레벨 구간별 `수련` 요구 경험치 및 비용 (`train.go`)
| 구간 | 필요 경험치 | 수련 비용 (`필요XP / 20`) | 비고 |
|---|---:|---:|---|
| Lv 1 → 2 | 128 | 6냥 | 훈련장 몹 2마리 |
| Lv 10 → 11 | 1,536 | 76냥 | 초보동굴 배트맨 2~3마리 |
| Lv 20 → 21 | 8,192 | 409냥 | Lv 21부터 `귀환` 시 MP 0 초기화 |
| Lv 27 → 28 | 28,672 | 1,433냥 | 남부 1v1 클러스터 진입 시점 |
| Lv 35 → 36 | 91,384 | 4,569냥 | 중반 골드·방어구 투자 전환점 |
| Lv 44 → 45 | 207,360 | 10,368냥 | 기념품점 10만냥 방어구 풀셋 구간 |
| Lv 50 → 51 | 387,581 | 19,379냥 | 권법가 광역 `변수나한권` 해금 |
| Lv 68 → 69 | 1,699,616 | 84,980냥 | 완치수/도력수박스 확보 구간 |
| Lv 80 → 81 | 3,505,139 | 175,256냥 | `윷판 도` 진입 구간 |
| Lv 100 → **무적** | 11,384,959 | 569,247냥 | **1차 전직 (Lv 2 리셋)** |
| 무적 Lv 127 → **초인** | 100,000,000 | 5,000,000냥 | **최종 전직** |

### `무적` 진입 후 최적 `무적수련` 순서 (`100만 × (완료 수)` 누진 비용)
나머지 7개 직업 수련 총비용은 `100만 × (1+2+3+4+5+6+7) = 2,800만 XP`로 순서와 무관하게 고정이지만, **DPS 배율을 폭발시키는 직업을 맨 먼저 완료**해야 이후 1억 XP 파밍 시간이 3~4배 단축됩니다.

1. **무사** (`room:01053` 연무관, `SPALADIN`): **평타 1~8배(`평균 4.05x`) 즉시 해금** — 최우선 1순위! (초반 최악의 직업을 후반 무적수련 #1로만 가져오는 것이 핵심)
2. **검사** (`room:01017` 검무관, `SFIGHTER`): `맹공` + `반탄강기` + `영자팔법`
3. **권법가** (`room:01015` 국술관, `SBARBARIAN`): `차기` + `변수나한권` + `교란` *(권법가 시작 시 자동 보유 — 스킵)*
4. **불제자** (`room:01036` 소림사, `SCLERIC`): `참선` + `신원법` + `퇴마` + `회복`
5. **도술사** (`room:01034` 도선관, `SMAGE`): `정령소환술`
6. **포졸** (`room:01038` 포도청, `SRANGER`): `활보법`
7. **자객** (`room:01019` 자객객잔, `SASSASSIN`): `분신술` + `기습`
8. **도둑** (`room:01055` 도귀당, `STHIEF`): `타구봉법`

---

## 2. 스피드런 핵심 메커니즘 (코드 + 실전 검증)

### 2-1. 레벨 차 경험치 페널티 없음 (`creature.go:1894`)
- 몬스터 처치 시 기여 경험치는 `expGain = (monsterExp * damage) / hpMax`로 계산되며, **플레이어와 몬스터 간 레벨 차 감쇠가 전혀 없습니다.**
- 따라서 "내 레벨대 사냥터"가 아니라 **생존 가능한 범위 내에서 `XP/HP` 비율과 리젠 밀도가 가장 높은 방**을 선제 점령하는 것이 최단 루트의 절대 원칙입니다.

### 2-2. 4인 파티(`따라`/`그룹`) **2.0배 리더 경험치 증폭 엔진** (`creature.go:1916`, `group.go:16,147-160,498-520`) — **실전 검증 완료**
정식 게임 내 그룹 시스템을 활용하면 솔로 대비 리더의 **킬당 경험치를 약 2.0배(최대 +100%)**로 증폭할 수 있습니다.
1. 최대 4명(`maxLegacyFollowers = 4`)까지 `<리더이름> 따라`로 팔로워를 붙일 수 있습니다.
2. **안전 앵커(Anchor) 원리**: `GroupMemory.Snapshot`은 팔로워가 리더와 **같은 방에 있을 것을 요구하지 않습니다.** 따라서 팔로워 2명을 광장에서 `<리더이름> 따라` 후 안전 구역인 **`백화점 로비`(`room:01002`, `noPlayerKill`)**에 대기시켜 두면 사망 위험 0%로 `followerCount = 3`이 상시 유지됩니다.
3. **1타 태깅(Tagger) 원리**: 동행 팔로워 1명(자동 이동 `NewGroupMoveHandler`로 리더를 추적)이 몬스터에게 **단 1타(1+ 피해)**를 입히고 리더가 나머지 ~99% 피해를 주면 `leader.expGain < monsterExp` 조건이 성립합니다. 이때 `followerCount >= 3`이면 `expGain + (expGain/2)*3 > 2*monsterExp` 분기를 타면서 **리더에게 `+expGain`(+100% 보너스, 총 ~1.96~1.99배 XP)**이 지급됩니다!
4. **주의 제약 (`recall.go:45-47`)**: 그룹 상태에서는 `귀환` 명령어가 차단(`"먼저 그룹에서 나오세요."`)됩니다. 파티 런은 반드시 **도보 귀환**을 사용하며, 일방통행 구덩이(`room:08888`) 등 비상 탈출 시에만 `나 따라`로 임시 해산 → `귀환` → 광장 재결합을 수행합니다.
5. **실측 증명**: `:14004` 서버에서 4인 파티 권법가(`파티권법`)가 500 XP `배트맨`당 **~960 XP**를 획득하며 **Lv 1 → Lv 16을 5분 47초(무사망)** 만에 돌파(솔로 대비 ~3배 빠름), Lv 32→33 구간에서 **3,476 XP/min**을 실증했습니다.

### 2-3. 권법가(Barbarian) 압도적 1티어 이유 (`attack.go`, 4직업 13시간 비교 검증)
- **맨손 자동 스케일링**: 권법가 맨손 피해는 `2d3+1 + (Lv+3)/4`로 자동 상승합니다.
  - **Lv 20 = 평균 10.75** (`진주검` 2d6+1 = 8.0 초과)
  - **Lv 29 = 평균 13.00** (`목검` 2d8+1 = 10.0 초과)
  - **Lv 48 = 평균 17.75** (`솔개 검` 17.0 초과)
- **무기 비용 0냥 · 무기 파손 0% · 무기 펌블 0%** — 초반~Lv 50+까지 무기 구매·수리·드랍 손실이 전무합니다.
- **최고 체력 성장 + 독립 쿨타임 스킬 위빙**: 평타(1초) 사이에 `차기`(5초)와 Lv 50 광역 **`변수나한권`**([advanced_combat_skills.go:52](file:///workspace/muhan/internal/engine/command/advanced_combat_skills.go#L52), 방 안 모든 적 타격)을 끼워 넣어 솔로 DPS 1위를 유지합니다.
- **반면 무사(Paladin)가 초반 최악인 이유**: `attackActorAlreadyFighting` 규칙으로 전투 중 수동 `<몹> 공`(1초)이 차단되어 3초 자동 반격(`playerRetaliate`)에 묶이며, 성향 < 0 시 피해 반감까지 겹칩니다. 13시간 실전에서 무사는 최고 Lv 25(`fight_timeout` 115회)에 머물러 **초반 선택 금지 / `무적수련` #1 전용**임이 입증되었습니다.

### 2-4. 무기 계열 · `MENONL`(마법무기 전용) · `MNRGLD`(고정골드 vs 드랍률)
- **무기 계열 = 반드시 `2.검` (Thrust, type=1)**: 생성 시 선택한 계열 외 무기(예: `석궁` type=4)를 장착하면 숙련도 0% → **매 타격 5% 확률로 무기 떨어뜨림(펌블)**이 발생합니다([attack.go:875](file:///workspace/muhan/internal/engine/command/attack.go#L875)). 엔드게임 최강 무기(`솔개 검`, `의천검`, `빔 샤벨`, `파괴검`, `바람의 검`)가 모두 검 계열입니다.
- **`MENONL` (마법무기 전용 보스)** ([formation_skills.go:347](file:///workspace/muhan/internal/engine/command/formation_skills.go#L347)): 무기 속성 **`adjustment >= 1`**(`+1` 이상)인 검으로만 온전한 피해를 줄 수 있습니다. 상점 `진주검`/`목검`은 `adj=0`이므로 통하지 않습니다.
  - **핵심 팁**: 45,000 XP / 60,000냥을 주는 **`윷판 도`는 `MENONL`이 없습니다!** 즉, 마법 검 파밍 전에도 권법가 맨손이나 일반 검으로 100% 타격 가능합니다. 반면 `개`/`걸`/`모`/`대마왕 카오스`는 `+1` 이상 마법 검이 필수입니다.
- **`MNRGLD` 트레이드오프** ([dm_support.go:837,899](file:///workspace/muhan/internal/engine/command/dm_support.go#L837)):
  - `MNRGLD` **있음** (`브루들링` 8,000냥, `도` 60,000냥, `대마왕 카오스` 150,000냥): **100% 고정 풀골드 드랍** 대신 아이템 드랍 확률이 `1/50`(2%/슬롯)으로 낮습니다.
  - `MNRGLD` **없음** (`배트맨`, `지친 도사의 유령`, `걸`): 골드는 `10%~100%` 랜덤이지만 아이템 드랍 확률이 `1/10`(10%/슬롯)으로 **5배** 높습니다(`지친 도사의 유령` 20% `솔개 검`, `걸` 20% `파괴검`).
- **무기 수리** ([repair.go:80-125](file:///workspace/muhan/internal/engine/command/repair.go#L80-L125)): `수리점`(`room:01025`)에서 장비 해제 후 `shotsCurrent <= max(3, shotsMax/10)` 시 가격의 `1/4`로 수리 가능(내구 >0 시 파손 5%, 0 시 15%). **⚠️ 인챈트 소실 주의 (`repair.go:117`)**: `roll(1,50) > piety` 시 마법 검(`솔개 검 +3`, `파괴검 +5`)의 **`adjustment`가 0으로 초기화**되어 `MENONL` 보스 타격 능력을 잃습니다! 신앙심이 낮은 권법가·검사는 마법 검 수리보다 재파밍을 권장합니다.

### 2-5. 생존 · 회복 · 방어력(AC) · 버프 핵심 규칙
- **방어력(AC)은 민첩보다 맷집(CON)이 2.5배 중요 ([creature.go:1175-1187](file:///workspace/muhan/internal/world/state/creature.go#L1175-L1187), `src/player.c:1031-1035`)**:
  - `AC = 100 - 5*(bonus[CON]+4) - 2*(bonus[DEX]+4) - 장비AC - 버프AC` (화면 표시 `방어력 = 100 - AC`, **높을수록 좋음**).
  - 즉, 맷집 보너스 1단계당 **방어력 +5** (민첩의 **2.5배**) + 레벨당 최대 HP + 자연 회복량까지 동시에 오릅니다! 동일 7부위 기념품점 장비 기준 CON 16 권법가(`방어력 76`)가 CON 8 검사(`방어력 58`)보다 **방어력 18이나 높음**을 실전 세이브로 검증했습니다.
- **광장 이중 버프**: `통계 무한 광장`(`room:01001`)은 `healFast`(고속 회복)와 `magicExtend`(버프 지속 연장)를 모두 갖추고 있어, 휴식과 `성현진`·`수호진`·`발광`·`은둔감지술` 시전은 무조건 광장에서 합니다.
- **직업별 무도력(0 MP) 핵심 자버프 (실전 필수)**:
  - **검사 Lv 1+**: **`기공집결`** (`+3 STR`, 240초) / **Lv 50+**: **`반탄강기`** (`방어력 +15, THAC0 -1`, 근접 피격 반사, 500초)
  - **권법가 Lv 50+**: **`잠력격발`** (`+2 pDice` → 평타·차기 및 **`변수나한권` 타깃당 +8 피해**, `+50 HPmax, +20 MPmax`, 120초)
- **물약 0초 쿨타임**: `회복단`(300냥, `room:01044`)은 쿨타임이 **0초**입니다. 전투 중 HP 68% 이하 선제 복용, 42% 이하 연속 복용(2~3개)으로 도망·사망 없이 5,000~8,000냥 몹을 100% 마무리하는 것이 압도적으로 흑자입니다.
- **Lv 21+ `귀환` 도력 전소 + 중독 HP·MP 동시 정지 함정** ([recall.go:50](file:///workspace/muhan/internal/engine/command/recall.go#L50), `src/player.c:722-726`): Lv 21~100에서 `귀환`을 쓰면 **도력(MP)이 0으로 초기화**됩니다. 여기에 `*중독*`(`ill=1`)이 걸리면 HP뿐 아니라 **MP 자연 회복까지 완전히 정지**해 `해독 주문`을 영원히 못 쓰는 교착에 빠집니다. **Lv 21+에서는 도보 귀환 + `해독단`(500냥) 2개 상시 휴대**가 필수입니다.

---

## 3. 최적 캐릭터 빌드 및 파티 구성

| 용도 | 추천 직업 | 추천 종족 (순합 보너스) | 초기 스탯 (`힘 민 맷 지 신`) | 시작 무기 | 선택 이유 |
|---|---|---|---|---|---|
| **솔로 / 파티 리더 1순위** | **권법가 (2)** | **도깨비족 (8)** (`+8`: 힘+1 민+3 맷+5 지-1) | `18 15 11 5 5` *(실효 19/18/16)* | `2.검` | 맨손 자동 스케일링(무기비 0·펌블 0), 최고 HP·AC(CON 16), `차기`+Lv50 **`잠력격발`+`변수나한권`** |
| **솔로 2순위 (무기 특화)** | **검사 (4)** | **난장이족 (1)** (`+6`: 힘+5 민+2 신-1) | **`18 11 15 5 5`** *(CON 우선!)* | `2.검` | 검 숙련도 4배 가속(`768`), `기공집결`+`맹공`+Lv50 `반탄강기`; 버그 #3 수정 후 Lv 15~22 `room:04179 자객 사부`에서 무료 **`자객검`(+2 `MENONL`)** 직파밍(잉여분 전당포 ~5,700냥 매각!) |
| **파티 동행 태거 (1인)** | **권법가 (2)** | **도깨비족 (8)** | `18 15 11 5 5` | `2.검` | 높은 생존력, `따라` 자동 추적, 1타 태깅으로 리더 2.0배 XP 해금 |
| **파티 안전 앵커 (2인)** | **불제자 (3)** | **도깨비족 (8)** | `5 12 14 5 18` | `2.검` | `<리더> 따라` 후 `백화점 로비`(`room:01002`) 안전 대기 → 사망 0%로 `followerCount=3` 유지 |

> ⚠️ **절대 피해야 할 함정 선택**:
> - **인간족 (7)**: `힘-3, 맷집-1 (순합 -4)` 최악의 함정 종족.
> - **무사 (6) 스타트**: 초반 3초 자동반격 강제 + 성향 패널티로 성장 속도 최하위. 반드시 `무적수련` #1로만 습득.

---

## 4. 구간별 최단 루트 · 쇼핑 · 명령어 완벽 로드맵 (Phase 0 → Phase 5)

모든 경로는 허브 **`통계 무한 광장`(`room:01001`)** 기준 검증된 최단 명령어입니다.

### 주요 상점 · 수련장 빠른 이동표 (`room:01001` 출발)
| 시설 | 방 ID | 이동 명령어 (거리) | 주요 구매 / 용도 |
|---|---|---|---|
| **방어구점** | `room:01029` | `백화점 → 위 → 방어구점` (3) | 초반 가죽 풀셋 6부위 (277냥) |
| **귀금속점** | `room:01023` | `백화점 → 귀금속점` (2) | 목걸이·귀걸이 (15냥) |
| **서점** | `room:01048` | `백화점 → 위 → 위 → 서점` (4) | 필수 주문서 7종 (`회복/발광/성현/수호/해독/귀환/은둔감지`) |
| **한약방** | `room:01044` | `백화점 → 위 → 위 → 한약방` (4) | `회복단`(300냥), `해독단`(500냥), `쌍화탕`(199냥), `안약`(1,000냥) |
| **무기점** | `room:01077` | `백화점 → 위 → 무기점` (3) | 비권법가용 `진주검`(20,000냥), `목검` |
| **기념품점** | `room:01071` | `백화점 → 기념품점` (2) | 중반 최강 방어구 10부위 (100,000냥, +30 AC) |
| **수리점** | `room:01025` | `백화점 → 위 → 수리점` (3) | 장비 해제 후 내구도 수리 |
| **고급 매장** | `room:04111` | `백화점 → 고급매점` (2) | `완치수박스`(40만냥), `도력수박스`(8만냥) |
| **국술관 / 검무관 / 연무관 / 도선관** | `01015/01017/01053/01034` | `지존관 → (위→국술관 / 검무관 / 연무관 / 도선관)` (2~3) | 직업 수련 및 `무적수련` |

---

### Phase 0: 시작 60초 세팅 (Lv 1, 초기 자금 1,000냥)
1. 시작 방에서 `밑` → `통계 무한 광장`(`room:01001`).
2. *(4인 파티 런 시)* 팔로워 3명 접속 → 광장 집결 → 전원 `<리더이름> 따라` → 앵커 2명은 `백화점` (`room:01002` 로비 안전 대기).
3. **방어구점**(`room:01029`): `갑옷 사`, `모자 사`, `바지 사`, `신발 사`, `아대 사`, `방패 사` → `모두 입어` (277냥).
4. **귀금속점**(`room:01023`): `목걸이 사`, `귀걸이 사` → `모두 입어` (15냥).
5. **서점**(`room:01048`):
   - **즉시 구매**: `회복비전 사/배워`(100냥) + **`발광지전 사/배워`(300냥 — 야간 `초보동굴` 시야 필수!)** + `성현비전`(268냥)
   - **초반 자금 확보 직후 순서대로**: `수호비전`(346냥) → `해독비전`(750냥) → `귀환비전`(891냥) → `은둔감지비전`(444냥, **주문명: `은둔감지술`**, `대마왕 카오스` 필수).

### Phase 1: Lv 1 → Lv 5 (소요 1~2분)
- **사냥터**: `훈련장 미로`
  - `room:00207` (`왕박쥐`, HP 15 / 100 XP / 10초 리젠): `나가는길 → 수련장 → 북 → 북 → 북` (5칸)
  - `room:00212` (`창녀`, HP 1 / 100 XP / 10초 리젠): `나가는길 → 수련장 → 북 → 북 → 서 → 북 → 북` (7칸)
- **주의**: `room:00228`은 일방통행 구덩이 함정(`room:08888`)이므로 절대 진입하지 마세요.

### Phase 2: Lv 5 → Lv 27 (초보동굴 배트맨 7방 루프 — 4인 파티 5분대 Lv 16 돌파 구간)
- **사냥터**: **`초보동굴`** (`room:04403, 04405, 04406, 04412, 04415, 04418, 04419`, **`maxLevel: 45`**)
  - 진입 경로 (`room:01001 → room:04403`, 13칸): `나가는길 → 수련장 → 북×7 → 초보동굴 → 북×3`
  - **`배트맨`**: HP 120 / **500 XP (4인 파티 ~960 XP!)** / 100~1,000냥 / 평균 피해 8 / 60~100초 리젠.
  - 진입 전 광장에서 **`발광 주문` + `성현진 주문` + `수호진 주문`** 시전 (`초보동굴`은 `darkNight` 속성이어 야간에 `발광` 없으면 몬스터·출구 식별 불가).
- **비권법가(검사·도술사) 필수 분기 (Lv 15~20)**:
  - **수련을 잠시 중단하고 20,200냥을 선저축**하여 `무기점`(`room:01077`)에서 **`진주검`(20,000냥, 2d6+1)**을 먼저 구매·장착하세요. (실전에서 소지품 창이 꽉 차면 구매 실패하므로 잡템 정리 필수!)
  - 권법가는 맨손이 Lv 20에 `진주검`을 추월하므로 무기비 0원으로 직행합니다.

### Phase 3: Lv 27 → Lv 48 (남부 산악·막사 무사망 1v1 7방 루프 + 기념품점 풀셋 완성)
- **사전 준비**: `한약방`(`room:01044`)에서 **`회복단` 18개(5,400냥) + `해독단` 2개(1,000냥)** 상시 휴대. Lv 21+이므로 귀환은 반드시 **도보(7~17칸)** 사용!
- **⚠️ 저그 구역(`room:08902~08943`) 함정 주의 (2차 12시간 실전 규명)**:
  - `브루들링`(`room:08904, 08907`, 5,500 XP)은 **`armor: -127`**이라 Lv 48(`THAC0 5`) 기준 명중률이 **20%(실효 HP 3,000 → `1.83 effXP/hit`)**에 불과할 뿐 아니라, 모든 진입 통로(`room:08903, 08905, 08939`)에 Lv 127 **`애벌레`(`MAGGRE + MPOISS + MBRETH`, 10d4+10, `THAC0 -20`)**가 고정 배치되어 중독·브레스 전멸을 유발합니다!
- **진정한 최강 사냥터 (광장 7~17칸, 함정 0 · 독 0 · 브레스 0 · `애벌레` 0 · 명중률 70%!)**:
  1. `산악지대` (`room:04174, 04175`, 8~10칸: `나가는길 → 남×5(비밀출구) → 남동 → 북 → 동`): **`아기늑대`** — HP 400 / `armor -25` (명중 70%, **`7.00 effXP/hit` — `브루들링`의 3.8배!**) / **4,000 XP (파티 8,000!)** / **5,000냥**
  2. `산악 늪지대` + `막사 1v1` (`room:04170, 04171, 04176, 05015, 05018`, 9~17칸): **`병사`** — HP 400 / `armor -20` (명중 70%, **`4.72 effXP/hit` — `브루들링`의 2.6배!**) / **2,700 XP (파티 5,400!)** / **5,000냥** / `THAC0 6` (피격률 낮음, 200~300초 리젠)
  - *(주의: `room:00072`→`room:04181` `남` 출구는 `secret` 플래그이므로 화면에 안 보여도 `남` 입력 시 통과됩니다. 인접 `room:04172`(`trap: 7` 경보함정)·`04173`·`04178`(`초왕 금위군`)은 영구 회피하세요.)*
- **핵심 방어구 마일스톤 (Lv 40~44, 70,000~100,000냥 저축)**:
  - 수련을 잠시 멈추고 `기념품점`(`room:01071`)에서 중반 방어구를 교체합니다(주요 7부위 70,000냥 = `+27 AC`, 전체 10부위 100,000냥 = `+30 AC` → `수호진` 포함 **AC 81~100** 도달).
  - **필수 교체 매크로** (`shop.go:108` 소지품 한도 회피): `모두 벗어` → 구형 가죽 방어구 전부 `버려` → **1부위 구매 → 즉시 `입어` 반복**! (한꺼번에 사면 인벤토리 가득 차서 구매 실패).

### Phase 4: Lv 48 → Lv 75+ (무사망 울트라 15방 막사·늑대·갑바맨 팩토리 · Lv 50 핵심 스킬 · 완치수박스)
- **Lv 48 → Lv 75 (`t3`, 권법가 Lv 50 `잠력격발`+`변수나한권`, 검사 Lv 50 `반탄강기` 해금!)**:
  - **🏆 무사망 울트라 15방 팩토리** (`world_full.json` 전수 AC-보정 실효 XP/타격 검증 완료, 전 경로 함정·독·브레스·`MENONL`·`애벌레`·보스 발차기 폭딜 **0건**!):
    1. `삼거리` (`room:04141`, 광장 **5칸**): **`갑바맨`** (`500 HP` / **`6,000 XP`** / `7,000냥` / `AC -25` 명중 90% / `180초` 리젠 — **전 월드 안전 몹 실효 XP/타격 1위!**)
    2. `아기늑대` 5방 (`room:04191, 04174, 04175, 04193, 04194`, 9~13칸): **5×`아기늑대`** (`400 HP` / `4,000 XP` / `5,000냥` / `AC -25` — 합 `20,000 XP / 25,000냥`)
    3. `산악·막사 병사` 9방 (`room:04170, 04171, 04176` + 2마리방 `room:05005, 05007, 05011, 05016` + 1마리방 `room:05015, 05018`, 9~17칸): **13×`병사`** (`400 HP` / `2,700 XP` / `5,000냥` / `AC -20` 명중 95% / 100~200초 초고속 리젠 — 합 `35,100 XP / 65,000냥`)
    - **1루프 총합**: **`61,100 XP` + `97,000냥`** (4인 파티 ~12.2만 XP). 실전 `v4.9~v4.11`에서 검사 **`7,251 XP/min`**(단일 봇 최고 기록), 권법가 **`6,093 XP/min`** 무사망 폭발 성장 달성!
  - **⚠️ 중후반 함정 구역 & 몬스터 직업 스킬 폭딜 경고 (실전 11시간 텔레메트리 규명)**:
    - **`조운 자룡` (`room:05014`, Lv 75 미만 금지!)**: 기본 평타(`nDice/sDice/pDice` 평균 45)·비선공·무독·무브레스라 겉보기엔 안전해 보이지만, **직업이 `Barbarian`(권법가)이라 동일 틱에 평타(52) + `crtKick`(발차기 74~121) = 단일 틱 최대 173 폭딜**을 꽂아 Lv 55~61(HP 246~270) 캐릭터를 즉사시킵니다! 몬스터 안전성 평가 시 주사위 피해뿐 아니라 **`class` 직업 스킬(`crtKick`/`crtBash`)**을 반드시 확인하고 `조운 자룡`은 HP 400+(`Lv 75+`) 이후에 진입하세요.
    - `연구실`(`room:02780` `프랑켄슈타인`)은 **`MDISIT`(장비 파괴) + `MENEDR`(경험치 흡수) + `AC -120`** 조합이라 실효 XP/타격이 `병사`보다 낮고 장비만 파손됩니다.
    - `혼돈의 땅`(`room:03605~03609`)은 전원 **`AC -127` + `MENONL`**(맨손 권법가 피해 0!)이라 실효 XP/타격이 **`갑바맨`의 1/4**에 불과합니다.
    - `외길`(`room:08517`→`08519`), `맨투맨존 함정`(`room:04142, 04145, 04147, 04149, 04150, 04154, 04157`), `산악 늑대`(`room:04180, 05003`, `MPOISS+MENONL`), `막사 경보`(`room:05021`)는 모두 회피하세요.
  - **자금 48만 냥 확보 즉시**: `고급 매장`(`room:04111`, 광장 2칸: `백화점 → 고급매점`)에서 **`완치수박스`(40만 냥)** + **`도력수박스`(8만 냥, 버그 #16 수정으로 정상 작동!)** 구매 → Lv 75+ `윷판 도` 직행 체제 완성!

### Phase 5: Lv 80 → Lv 100 → `무적` Lv 2~127 → `초인` Lv 127 + 올스탯 최대치
- **Lv 80 → Lv 100 & 무적 Lv 2 → Lv 60 (`t5`, 최강 효율 구간)**:
  - **`윷판 도` 5방 순회** (`room:04705, 04711, 04720, 04723, 04727`, 11칸: `나가는길 → 북 → 동×3 → 북 → 동 → 북×2 → 문 → 북`)
  - **`도`**: HP 6,000 / **45,000 XP (4인 파티 90,000 XP!)** / **60,000냥 고정(`MNRGLD`)** / 피해 86 / **`MENONL` 없음!**
  - 상태이상 대비: `해독`(독), `쌍화탕`(199냥, `*질병*`), `안약`(1,000냥, 실명).
  - **Lv 100 도달 시**: 수련장에서 `수련` → **`무적` 승급 (Lv 2 리셋)** → 즉시 `윷판 도`로 복귀해 100만 XP 모아 **`연무관`(`room:01053`)에서 무사 `무적수련` 최우선 완료** (`평균 4.05x` 평타 해금 → 킬 속도 4배 폭발!).
- **무적 Lv 60 → Lv 127 & 초인 올스탯 `향상` 엔드게임 (`t6`)**:
  1. **`윷판 걸`/`모` 확장** (`+1` 이상 마법 검 필수): **`걸`**(40,000 XP, **20% 드랍 `파괴검` 2d3+20 / `+5` 보정 = 평균 29.0!**) + **`모`**(80,000 XP / 100,000냥).
  2. **`지하동굴 대마왕 카오스`** (`room:05051~05076`, 진입 경로 37칸: `나가는길 → 북 → 서×8 → 동 → 북 → 동 → 북×5 → 서 → 북×2 → 서 → 남 → 서×2 → 남×2 → 교문 → 비밀문 → 위 → 북×2 → 서 → 북×2 → 밑 → 북`, **`minLevel: 100`**, 귀환은 인접 `room:05050` `카오스의 밀실`에서 **`광장` 1칸 직통!**):
     - **`대마왕 카오스`**: HP 10,000 / **100,000 XP (4인 파티 200,000 XP!)** / **150,000냥 고정** / `MINVIS`(광장에서 **`은둔감지술 주문`** 필수) + `MENONL`(`파괴검` 등 `+1` 이상 마법 검 필수) + `완치수박스`.
  3. 무적 Lv 127 도달 + 7종 `무적수련` 완료 → `수련`으로 **`초인 Lv 127`** 승급 → `대마왕 카오스` 반복 사냥으로 회당 300만 XP + 300만 냥씩 `향상` 완료 (HP 3,000 / MP 2,000 / 5스탯 45).

---

## 5. 13시간+ 실전 자율 플레이 최종 벤치마크 및 최단 도달 시간 추정

### 5-1. 5개 격리 서버 최종 성적 요약 (2026-12-02 02:12 ~ 15:54 KST)

| Run ID (포트) | 구성 / 직업·종족 | 가동 시간 | 최고 레벨 (최고 XP / 최고 골드) | 최종 레벨 (최종 XP) | 최고 실측 구간 XP/min (무사망) | 핵심 장비 돌파 | 총 사망 | 핵심 검증 결과 |
|---|---|---:|---|---|---:|---|---:|---|
| **`v12_barb`** (`:14002`) | **솔로 권법가** (도깨비족) | 791.1분 (13.2h) | **Lv 48** (402,775 XP / 100,589냥) | Lv 43 (199,287) | **3,982 XP/min** (Lv 46→47, `t2`) | **기념품점 방어구 교체 완료** (AC 71/81) | 34 *(v3.2~3.3 `초왕 금위군` 전멸 포함)* | **솔로 압도적 1위**. 55분 연속 무사망 2,200~3,982 XP/min + 순골드 +1,720냥/분 실증 |
| **`party_barb`** (`:14004`) | **4인 파티 권법가** (도깨비족 1리더+1태거+2앵커) | 417.6분 (7.0h) | **Lv 36** (108,321 XP / 12,209냥) | **Lv 36** (101,100) | **3,476 XP/min** (Lv 32→33) / **1,622 XP/min** (Lv 13→16) | — | 20 *(v2.9 구덩이 재귀버그 전후)* | **초반 최단 세계기록: Lv 1→16 단 5분 47초!** 킬당 ~1.96~1.99배 XP 실측 증명 |
| **`v12_fighter`** (`:14001`) | 솔로 검사 (난장이족) | 742.0분 (12.4h) | **Lv 39** (177,824 XP / 15,964냥) | Lv 32 (66,776) | 891 XP/min (Lv 27→28) | — | 다수 *(후반 나체 사망 루프)* | `진주검` 미구매 시 맨손 1d3=2 한계로 중반 DPS 붕괴 실증 |
| **`v12_mage`** (`:14003`) | 솔로 도술사 (요괴족) | 789.3분 (13.2h) | **Lv 33** (105,839 XP / 30,253냥) | **Lv 33** (96,505) | 1,085 XP/min (Lv 31→32) | **`진주검` 구매·장착 완료** | **4 (최저!)** | 잡템 정리 후 `진주검` 구매 즉시 Lv 27→33 급상승; 13시간 단 4사망 최고 안정성 |
| **`v12_paladin`** (`:14000`) | 솔로 무사 (난장이족) | 789.0분 (13.2h) | **Lv 25** (38,143 XP / 14,031냥) | Lv 16 (28,623) | 805 XP/min (Lv 24→25) | — | 19 (`fight_timeout` 115회) | Lv 40 미만 3초 자동반격 제약으로 초반 최하위 확정 |

### 5-2. 주요 레벨 마일스톤 도달 시간 비교 (단위: 분, 최초 도달 기준)

| 마일스톤 | `party_barb` (4인 파티 권법가) | `v12_barb` (솔로 권법가) | `v12_fighter` (솔로 검사) | `v12_mage` (솔로 도술사) | `v12_paladin` (솔로 무사) |
|---|---:|---:|---:|---:|---:|
| **Lv 5** | 4.03분 | 2.48분 | **2.01분** | 3.18분 | 2.64분 |
| **Lv 10** | 4.97분 | **3.47분** | 4.56분 | 6.29분 | 8.30분 |
| **Lv 13** | **4.97분** | 11.04분 | 6.22분 | 8.39분 | 11.75분 |
| **Lv 16** | **5.79분 🏆** | 16.69분 | 23.47분 | 17.29분 | 18.72분 |
| **Lv 20** | 47.67분 *(v2.8 귀환 버그 정체)* | **21.21분** | 30.54분 | 26.78분 | 31.50분 |
| **Lv 25** | 79.59분 | **35.49분** | 58.58분 | 324.60분 *(v2.2 오탐 4h)* | 51.16분 |
| **Lv 30** | 122.47분 | **77.13분** | 98.02분 | 497.27분 | — |
| **Lv 35** | **162.44분 🏆** | 177.25분 | 189.63분 | — | — |
| **Lv 40** | — | **298.63분** | — | — | — |
| **Lv 44** | — | **348.55분** | — | — | — |
| **Lv 48** | — | **510.41분** | — | — | — |

> 💡 **주목할 역전 포인트**: `party_barb`는 초반 v2.8 그룹 `귀환` 버그로 Lv 16→20 구간에서 ~40분을 허비하고도, 버그 수정 후 **Lv 20→35를 단 114.8분** 만에 주파하며 솔로 권법가(156.0분)를 **Lv 35 시점에 추월(162.4분 vs 177.3분)**했습니다!

### 5-3. 무결점 클린 런 기준 최단 최고 레벨 도달 시간 추정 (실측치 기반 모델)

아래 표는 실측이 아닌 **모델 추정치**다(`무적`·`초인` 구간은 어떤 런에서도 실측되지 않았다). `v12_barb`·`party_barb` 무사망 클린 구간 실측 속도와 Go 서버 1초 턴·HP·XP 수식을 결합해, 알고리즘 버그·사망이 0건인 **클린 스피드런**의 단계별 예상 소요 시간을 산출했다.

| 구간 | 목표 누적 XP | 핵심 사냥터 | 솔로 권법가 예상 XP/min (소요) | **4인 파티 권법가 예상 XP/min (소요)** |
|---|---:|---|---:|---:|
| **Lv 1 → Lv 27** | 28,672 | 훈련장 → 초보동굴 `배트맨` | ~1,100 XP/min (**~26분**) | ~2,000 XP/min (**~14분**) |
| **Lv 27 → Lv 48** | 314,171 | 남부 7방 (`브루들링`·`아기늑대`·`병사`) + 기념품점 | ~3,500 XP/min (**~82분**) | ~6,500 XP/min (**~44분**) |
| **Lv 48 → Lv 80** | 3,505,139 | `약삽맨` → `솔개 검` → `놀이공원`/`혼돈` + `완치수박스` | ~22,000 XP/min (**~145분**) | ~42,000 XP/min (**~76분**) |
| **Lv 80 → Lv 100 (무적 승급)** | 11,384,959 | `윷판 도` 5방 (45k / 파티 90k XP) | ~90,000 XP/min (**~88분**) | ~175,000 XP/min (**~45분**) |
| **소계: 1차 만렙 (`Lv 100 → 무적`)** | **11,384,959** | — | **~5.7시간** | **~3.0시간 🏆** |
| **`무적` Lv 2 → Lv 127 + 7종 `무적수련`** | 128,000,000 | `무사 무적수련`(#1, 4.05x!) → `윷판 도/걸/모` → `파괴검` → `대마왕 카오스` | ~380,000 XP/min (**~5.6시간**) | ~720,000 XP/min (**~3.0시간**) |
| **소계: 최종 전직 (`초인 Lv 127`)** | **139,384,959** | — | **~11.3시간** | **~6.0시간 🏆** |
| **`초인` 올스탯 최대치 `향상`** *(HP 3000 / MP 2000 / 5스탯 45)* | ~240,000,000+ *(잔여 스탯·HP/MP 향상 합)* | `지하동굴 대마왕 카오스` (100k / 파티 200k XP, 150k냥) | ~450,000 XP/min (**+~8.9시간**) | ~850,000 XP/min (**+~4.7시간**) |
| **총합: 무개조 서버 실질 완결 (`초인 Lv 127 풀스탯`)** | **~3.8억 XP** | — | **~20.2시간** | **~10.7시간 🏆** |

---

## 6. 실전에서 발견한 치명적 함정 · 사망 패턴 · 알고리즘 진화 기록 (`v1.0 → v3.3`)

### 6-1. 반드시 회피해야 할 10대 치명적 함정 (실전 사망 포스트모템)

| # | 위치 / 시스템 | 실제 현상 및 원인 | 대응책 |
|---|---|---|---|
| 1 | **`room:05501` (`고급 수련장`, `일본인`)** | 출구에 **`minLevel: 80`** 걸려 있어 Lv 80 미만 진입 불가 | 초반 루트 제외, `world_map`에 `minLevel`/`maxLevel` 필터 필수 |
| 2 | **`room:04179` (`자객 사부`, `MHIDDN`)** | *(1차 구버전 서버 한정)* [attack.go](file:///workspace/muhan/internal/engine/command/attack.go)가 `creatureVisibleInRoomLook`으로 `MHIDDN` 직접 공격을 차단하고, [flee.go](file:///workspace/muhan/internal/engine/command/flee.go)가 `도망`마저 차단했음 | **2차 버그 #3·#8 수정으로 완전 해금!** 이제 비권법가 Lv 15~22 기준 100% 안전 10칸 경로(`나가는길→남×5→남동→북→위→남동`)로 **52.2% 무료 `자객검`(3d4+2 / `+2` `MENONL`)** 파밍 핵심 스팟으로 전환 |
| 3 | **`room:00228` → `room:08888` 구덩이 함정** | `훈련장 미로`의 `trap=1` 함정이 **출구 0개 `room:08888` ("구덩이에 빠졌어요..메롱~~~~")**으로 강제 낙하. 파티는 `귀환`도 막혀 v2.9에서 무한 재귀(`maximum recursion depth exceeded` 173회) 유발 | `room:00228` 영구 회피; 낙하 시 솔로는 `귀환`, 파티는 `나 따라` 해산 → `귀환` → 광장 재결합 |
| 4 | **`room:08517` → `room:08519` (`미이라의 방`) 구덩이 데드엔드** | `지친 도사의 유령`(`room:08516`) 진입 유일 통로인 **`room:08517`(`외길`)에 `trap: 1, trapExit: 8519`** 구덩이 함정이 설치되어 있어 출구 0개 `room:08519`로 강제 낙하(1차 `v12_barb` 247회 `nav_no_path` 고립 주범) | `room:08517`/`08519` 영구 회피, `t3` 루프에서 `room:08516` 제거 (무기는 무료 `자객검` → `윷판 걸` `파괴검` 직행!) |
| 5 | **`room:04152` (`맨투맨존` 3마리 합동 방)** | `room:04140→04141` 일방통행 진입 후 `약삽맨`/`갑바맨` 합산 146~216 피해/턴 집중 포화 | BFS `avoid_rooms`에 `room:04152` 영구 등록, 1v1 방(`04151, 04156`)만 출입 |
| 6 | **`room:04172/04173/04178` (`산악 늪지대` 경보함정) 및 `room:00431~00478` (`초왕 금위군`)** | `room:04172` 진입 시 **`trap: 7` 경보 함정**이 인접 `room:04173`의 Lv 55 선공·추적 `초왕 금위군`(`MFOLLO`, AC -20, 피해 24.5~42)을 즉시 소환·어그로 부착! `room:04178` 및 `room:00431~00478`에도 고정 배치되어 1차·2차 초반 사망의 최대 원인이었음 | **`room:04172`, `room:04173`, `room:04178` 영구 회피**! 저그 진입은 100% 안전 8칸 직통 루트 **`광장 → 나가는길 → 남×4 (room:00072 출 구) → 저그의입구 → room:08901`** 사용 |
| 7 | **`room:06032/06050` (`랩터 둥지 외각`)** | `랩터의화장실`(`06048`) 경유 시 선공 `벨로시렙터`(HP 800, 피해 45) 즉사 위험 | Lv 50+ 방어구 완성 전 진입 금지 |
| 8 | **`room:07994~07998` (`고르곤의 동굴`)** | 일방통행 + `noTeleport` + `darkAlways` + 독·도력흡수·혼란 복합 사망 구역 | 영구 진입 금지 |
| 9 | **나체 사망 스파이럴 (사망 시 레벨 하락 + 장비 드랍)** | 사망 시 경험치 손실(레벨 하락 가능)과 함께 착용 장비가 시체에 드랍됨. 무방비 상태로 즉시 고티어 사냥터에 재진입하면 `v12_barb`·`v12_fighter` 후반부처럼 연속 사망 루프 발생 | 사망 직후 **AC/장비 상태 재동기화 → 기본 방어구 재구매 → 안전 저티어 복귀** 3단계 복구 필수 |
| 10 | **서버 장시간 가동 시 동시 접속/세션 지연** | 10시간+ 연속 가동 후 재접속이 몰리면 서버 IP 제한(`"같은 주소에서 너무 많은 접속이 있습니다."`) 또는 세션 채널 드랍(`WARN dropping command to stalled session channel`) 발생 | 봇 재접속 시 지수 백오프(5~15초) 및 0.16s+ 커맨드 페이싱 적용 |

### 6-2. 자율 봇 알고리즘 진화 기록 (`v1.0 → v3.3`, 14회 실전 이터레이션)

| 버전 | 발견한 실전 문제 | 적용한 해결책 및 성과 |
|---|---|---|
| **v1.0 → v1.2** | 무한 전투 루프, `돈 주워` 불가, 무사 `"싸우고 있잖아요!"` 중단, `토기`/`토끼` 오타 | `<N>냥 주워` 파싱, 무사 `auto_fighting`, `displayName` 첫 어절 타게팅 |
| **v1.3 → v2.1** | 사망 후 나체 재진입, `room:05501` Lv 80 막힘, `석궁` 5% 펌블 | `sync_inventory` 재장착, `world_map` 레벨 필터, 검 단일 계열 + `*중독*`·무기파손 감지 |
| **v2.2 → v2.4** | 야간 `초보동굴` 암흑, 동명 방 탈동기화, `"잠겨"` 오탐(도술사 7,492회 차단!), `"은둔감지"` 주문명 오타, `자객 사부`(`MHIDDN`) | `발광지전` 자동 습득·시전, 출구+4방위 미니맵 방 식별, `"문이 잠겨"` 정밀 매칭, `"은둔감지술"` 수정 |
| **v2.5 → v2.7** | `펩시맨` 브레스, `room:04152` 3마리 우회, `귀환` MP 0 + 중독 교착 | `avoid_rooms` 도입, 도보 귀환(<=22칸), `해독단` 2개 + `회복단` 18개 선제 복용(HP 68%/42%) |
| **v2.8 → v2.9** | 도보 거리 확장, `모임`→`그룹` 수정, **4인 파티 엔진 최초 가동**, 그룹 `귀환` 차단, 권법가 약한 `사모검` 장착 | 4인 파티 **Lv 1→16 5분 47초 달성**, 도보 한계 45칸, 권법가 맨손 이하 무기 장착 차단 |
| **v3.0 → v3.1** | `기념품점` 인벤토리 가득 참, `room:00228→08888` 파티 무한 재귀, 이동 실패 후 맹목적 계속 진행 | `모두 벗어`→버리기→1부위씩 구매·착용, `00228` 회피 + 파티 임시 해산 탈출, 이동 검증 즉시 중단 |
| **v3.2 → v3.3** | `도술이호` 잡템(`(x6) 작은 활`)으로 `진주검` 구매 실패, `room:05026` 경유 중 `초왕 금위군` 급습 | 잡템 자동 정리(`도술이호` 즉시 `진주검` 구매 → Lv 33 돌파!), 남부 7방 클러스터 복구 + 이동 중 전투 회복 후 도주 |

---

## 부록: 본 공략집 검증에 사용된 산출물 (`tmp/speedrun/`)
- **무개조 서버 바이너리**: `tmp/speedrun/muhan-server` (`go build ./cmd/muhan-server/`)
- **전체 월드 그래프 덤프**: `tmp/speedrun/world_full.json` (3,638방 · 1,980배치몹 · 5,280아이템 · 1,112몹 원형)
- **자율 플레이 봇 엔진**:
  - TCP 클라이언트: [mud_client.py](file:///workspace/muhan/tmp/speedrun/bot/mud_client.py)
  - 월드 그래프 & BFS 길찾기: [world_map.py](file:///workspace/muhan/tmp/speedrun/bot/world_map.py)
  - 솔로 자율 에이전트 (`v3.3`): [agent.py](file:///workspace/muhan/tmp/speedrun/bot/agent.py)
  - 4인 파티 2.0배 XP 에이전트 (`v3.3`): [party_agent.py](file:///workspace/muhan/tmp/speedrun/bot/party_agent.py)
- **13시간+ 원본 텔레메트리 로그**: `tmp/speedrun/logs/{v12_barb,party_barb,v12_fighter,v12_mage,v12_paladin}.jsonl`

## 7. 24시간 연속 런 (2026-12-02 23:19 KST ~ 2026-12-03 23:19 KST)

> 격리 서버 5개(`:14000~:14004`)에서 v3.3 봇을 어제 세이브(권법이호 등)에서 이어하기. 서버 바이너리: `tmp/speedrun/muhan-server` (2026-12-02 02:15 빌드, md5 `83c5d21d0a445455fac48840fd603ec5`, 하드닝 커밋 `15c922a` 이전 트리). `무적`·`초인` 구간 시간은 5-3절 모델 추정치이며 이 런에서도 미실증이다.

- `v12_paladin`: Lv 19 / XP 28917 / 골드 137446 / room:05004 / 경과 2676.06분 (2026-12-03 23:19:13)
- `v12_fighter`: Lv 21 / XP 31796 / 골드 193365 / room:04403 / 경과 2676.11분 (2026-12-03 23:19:13)
- `v12_barb`: Lv 30 / XP 45063 / 골드 390467 / room:01001 / 경과 2675.99분 (2026-12-03 23:19:13)
- `v12_mage`: Lv 33 / XP 145278 / 골드 80922 / room:04410 / 경과 2675.86분 (2026-12-03 23:19:13)
- `party_barb`: Lv 37 / XP 137020 / 골드 13958 / room:04172 / 경과 2304.56분 (2026-12-03 23:19:13)

---

## 8. 2차 12시간 자율 플레이 및 Go 서버 버그 수정 병행 기록 (`2026-12-06 13:50 ~ 2026-12-07 01:50 KST`)

> **최종 상태**: ✅ **완료 (`2026-12-06 13:50 ~ 2026-12-07 01:50 KST`, 12.0시간 완주)** — 격리 서버 3대(`:14100~:14102`, 12회 무중단 롤링 패치), Go 서버 버그 **31건** 수정 및 전체 단위 테스트(`go test -p 1 -count=1 ./cmd/... ./internal/...`) 100% 통과, 런타임 서버 에러/패닉 **0건**.

### 8-1. 발견 및 수정된 Go 서버 버그 목록 (레거시 C `src/` 대조 검증)

| # | 파일 | 원인 (레거시 C 대비 누락/오류) | 실전 영향 | 수정 및 검증 테스트 |
|---|---|---|---|---|
| **1** | [death.go](file:///workspace/muhan/internal/world/state/death.go) | `PlayerDeath`가 사망 플레이어를 공격자 몬스터의 `w.enemies`에서 제거하지 않음 (`src/creature.c:485` `del_enm_crt` 누락) 및 플레이어 본인 `w.enemies` 미초기화 | `MFOLLO` 추적 몹(`초왕 금위군`)이 플레이어 사망 후에도 영구 어그로 유지 → **1,892회 연속 부활 리스폰 캠핑 사망** 유발 | `PlayerDeath`에서 공격자(및 무공격자 사망 시 방 내 몬스터) 적대 목록과 사망자 적대 목록 정리 (`TestPlayerDeathClearsMonsterEnemyAggroAndPlayerEnemies`) |
| **2** | [social.go](file:///workspace/muhan/internal/engine/game/social.go) | `NewWhoHandler`(`접속자`)에 원본 C `src/command5.c:434-456`의 `YELLOWI` / `TRAINBUL` 플래그 부여 로직 누락 | **`불사`(Class 11) 승급 영구 불가** 및 모든 `YELLOWI` 엔드게임 기술 봉인 | `접속자` 실행 시 버프(`PUPDMG`/`PPRAYD`/`PHASTE`/`PPOWER`/`PMEDIT`) 차감 후 `HP+MP>=4000 & 5스탯>=225` → `YELLOWI`, `>=5000` → `TRAINBUL` 부여 (`TestWhoHandlerGrantsYellowiAndTrainbulAtLegacyThresholds`) |
| **3** | [attack.go](file:///workspace/muhan/internal/engine/command/attack.go) | `findAttackCreatureTarget` / `findAttackPlayerTarget`가 `creatureVisibleInRoomLook`을 사용해 `MHIDDN`/`PHIDDN` 대상 차단 | `찾아`로 발견한 은신 몹(`room:04179 자객 사부` 등)을 이름으로 `공격`·스킬 타게팅 불가 (원본 C `find_crt`는 `PDMINV`/`MINVIS`만 차단) | `creatureTargetableByName` / `playerTargetableByName`으로 분리해 은신 대상을 이름으로 직접 공격 가능, `봐`/광역기는 은신 보호 유지 (`TestAttackHandlerCanTargetHiddenMonsterByName`) |
| **4** | [savegame.go](file:///workspace/muhan/internal/engine/command/savegame.go), [player_save.go](file:///workspace/muhan/internal/world/state/player_save.go) | 은행 계좌 없는 플레이어가 `저장` 시 무조건 `MarkBankDirty` + `SaveBank` 호출; `FlushDirtyPlayersAndBanks`가 미존재 계좌 dirty 엔트리 미정리 | 서버 로그에 `[PERSIST] ERROR explicit savegame SaveBank ... not found` **9,497건 폭주** 및 5분 주기 플러시 영구 실패 | 기존 은행 계좌 보유 시에만 dirty/save 수행, 주기 플러시 시 미존재 dirty 엔트리 정리 (`TestSaveGameHandlerSkipsMissingBankAndSavesExistingBank`, `TestFlushDirtyPlayersAndBanksClearsMissingBankEntry`) |
| **5** | [update_active.go](file:///workspace/muhan/internal/engine/game/update_active.go), [loop.go](file:///workspace/muhan/internal/engine/game/loop.go), [handlers.go](file:///workspace/muhan/cmd/muhan-server/handlers.go) | `playerRetaliate`(자동 반격)가 ① 재계산 전 stale THAC0/AC 사용, ② `MENONL`/`MMAGIC` 미검사, ③ `SPALADIN`(1~8x)·무사 Lv40+·`PUPDMG` 다연타·무기 숙련도 보너스 누락, ④ 킬 시 `GroupMemory` 미전달로 파티 2.0배 XP 0% 지급 | `무사`/`무적`/`초인`/`불사`는 전투 중 수동 `공`이 차단되어 자동 반격에 의존하므로 **엔드게임 DPS 75% 증발 + 파티 반격 킬 XP 50% 손실** | `playerRetaliate`에 C `attack_crt` 규칙 및 `GroupMemory` 2.0배 XP 최종화(`FinalizeMonsterDeathForActor`) 완비 (`TestPlayerRetaliateRespectsMENONLAndAppliesSpaladinMultiplier`, `TestLoopRetaliateKillGrantsGroupXPBonus`) |
| **6** | [train.go](file:///workspace/muhan/internal/engine/command/train.go), [invince_train.go](file:///workspace/muhan/internal/engine/command/invince_train.go), [advancement.go](file:///workspace/muhan/internal/engine/command/advancement.go) | 전직(`Lv 100→무적`, `무적→초인`, `초인→불사`), `무적수련`, `향상` 직후 `MarkPlayerDirty`/`QueueSave` 누락 | 전직·무적수련 직후 서버 재시작 시 진행 손실 위험 | `queueTrainPlayerSave` 공통화하여 모든 승급·무적수련·향상 경로 즉시 저장 큐잉 |
| **7** | [group.go](file:///workspace/muhan/internal/engine/game/group.go), [loop.go](file:///workspace/muhan/internal/engine/game/loop.go) | 세션 종료(`UnregisterSession`) 시 `GroupMemory` 미정리 (`src/player.c:285-311` 누락) 및 중복 로그인 인계 시 활성 세션의 `activeEffects` 조기 삭제 | 오프라인 팔로워가 영구 슬롯 점유·그룹 버그 유발, 재접속 시 버프 타이머 유실 | `GroupMemory.RemoveActor` 추가 및 `stillActive` 검사 후 완전 퇴장 시에만 정리 (`TestGroupMemoryRemoveActorAndLoopUnregisterCleanup`) |
| **8** | [flee.go](file:///workspace/muhan/internal/engine/command/flee.go) | `roomHasVisibleFleeThreat`가 `creatureVisibleInRoomLook`을 적용해 은신(`MHIDDN`)·투명(`MINVIS`) 공격자를 무시 (`src/command1.c:877` `ply_is_attacking` 위반) | 은신 몹(`자객 사부`)이나 `은둔감지술` 만료 중 `대마왕 카오스`에게 피격 시 이동·귀환·도망이 모두 차단되어 **100% 사망 소프트락** 발생 | `flee.go`에서 `creatureVisibleInRoomLook` 필터 제거하여 모든 교전 중 몬스터로부터 `도망` 가능 (`TestFleeHandlerAllowsFleeingFromHiddenOrInvisibleAttacker`) |
| **9** | [handlers.go](file:///workspace/muhan/cmd/muhan-server/handlers.go) | `"guard"`(`반탄강기`) 등록 시 `NewGuardHandler(world)`를 사용해 `deathFinalizer` 미연결 | `반탄강기` 처치 시 파티 2.0배 그룹 XP 및 즉시 저장 큐 누락 | `NewGuardHandlerWithDeathFinalizer(world, deathFinalizer)` 연결 (`serverMonsterDeathFinalizer` 공통화) |
| **10** | [death_finalizer.go](file:///workspace/muhan/internal/engine/command/death_finalizer.go), [magic_damage.go](file:///workspace/muhan/internal/engine/command/magic_damage.go), [magic_effect.go](file:///workspace/muhan/internal/engine/command/magic_effect.go), [handlers.go](file:///workspace/muhan/cmd/muhan-server/handlers.go) | 모든 공격 마법(`cast`)과 주문서/지팡이(`magicEffectApplyDamage`) 킬이 `deathFinalizer`를 우회해 `FinalizeMonsterDeath`를 직접 호출했고, `magicEffectApplyDamage`는 피해 기록(`RecordCreatureDamage`) 자체가 누락됨 | 도술사·파티 공격 주문 킬의 **2.0배 그룹 XP 100% 손실**, 지팡이/주문서 킬 시 **XP 0 지급** | `ContextDeathFinalizerKey`를 디스패처 컨텍스트에 주입하고 `magic_damage.go`·`magic_effect.go`에서 `RecordCreatureDamage` + `deathFinalizerFromContext` 호출 (`TestOffensiveSpellAndMagicEffectKillInvokeContextDeathFinalizerAndRecordXP`) |
| **11** | [update_active.go](file:///workspace/muhan/internal/engine/game/update_active.go), [death.go](file:///workspace/muhan/internal/world/state/death.go), [update_ply.go](file:///workspace/muhan/internal/engine/game/update_ply.go), [talk.go](file:///workspace/muhan/internal/engine/game/talk.go) | 몬스터 상태이상 부여 7곳(독가스·`MPOISS`·`MDISEA`·`MBLNDR`·실명/침묵/공포 주문)이 `Player.Tags`만 갱신하고 `Creature.Tags`를 미갱신; 사망 정리(`PlayerDeath` 등)가 `"poisoned"`/`"diseased"` 별칭을 제거하지 않음 | ① 몬스터 독·질병·실명·공포가 `Creature` 검사 로직(`update_ply.go` 틱, `attack.go` 실명, `공포해제`)에서 누락되고, ② 몬스터에게 중독/감염된 뒤 사망해도 `*중독*`/`*질병*` 표시가 **영구 잔류** | 7곳 모두 `monsterAddPlayerStatusTags`로 `Player`+`Creature` 동시 동기화, 사망 정리 및 `update_ply.go`에 `"poisoned"`/`"diseased"` 별칭 완비 (`TestMonsterStatusEffectsSyncCreatureTagsAndReflectKillGrantsGroupXP`, `TestPlayerDeathClearsMonsterEnemyAggroAndPlayerEnemies`) |
| **12** | [update_active.go](file:///workspace/muhan/internal/engine/game/update_active.go) | `PREFLECT`(`반사`/`이화접목`) 반사 피해로 몬스터 처치 시 `FinalizeMonsterDeath`를 직접 호출 (`FinalizeMonsterDeathForActor` 미사용) | 파티 플레이 중 `반사` 킬의 그룹 보너스 XP 및 저장 큐 누락 | `FinalizeMonsterDeathForActor(targetPlayer.ID, c.ID)`로 통합 (`TestMonsterStatusEffectsSyncCreatureTagsAndReflectKillGrantsGroupXP`) |
| **13** | [equip.go](file:///workspace/muhan/internal/engine/command/equip.go) | `입어`/`모두 입어`/`벗어`/`모두 벗어`/`무장`/`쥐어` 실행 시 `RecalculateAC`·`RecalculateTHACO` 미호출 (`src/command3.c` `compute_ac`/`compute_thaco` 누락) 및 무기 교체(`moveEquippedSlotToInventory`) 시 이전 무기의 `OWEARS`/`OWHELD` 태그 미제거 | 방어구·무기 장착 직후 `점수` AC 및 첫 수동 공격/`변수나한권` THAC0가 구값(나체 AC 등)으로 남아 방어력·명중률 손실 | 모든 장착·해제 경로에 `recalculateEquipCombatStats` 추가 및 교체 무기 태그 정리 (`TestEquipHandlersRecalculateACAndTHACOAndRejectBrokenWeapon`) |
| **14** | [equip.go](file:///workspace/muhan/internal/engine/command/equip.go) | `NewReadyHandler`(`무장`)가 `shotsCurrent < 1` 검사를 누락 (`src/command3.c:845` 위반 — `NewWearHandler`만 검사) | 내구도 0으로 파손된 무기를 계속 `무장`할 수 있는 버그 | `NewReadyHandler`에 `shotsCurrent < 1` 차단 추가 (`TestEquipHandlersRecalculateACAndTHACOAndRejectBrokenWeapon`) |
| **15** | [advancement.go](file:///workspace/muhan/internal/engine/command/advancement.go), [invince_train.go](file:///workspace/muhan/internal/engine/command/invince_train.go), [crafting_class_commands.go](file:///workspace/muhan/internal/engine/command/crafting_class_commands.go) | `applyLegacyLevelUp`(`수련`), `buyStatesAttribute`(`향상`), `applyClassChangeLevelDown`(레벨 하락), `invince_train`(`초인→무적` 강등)이 `RecalculateAC`·`RecalculateTHACO`를 미호출 (`src/player.c:856, 900` `compute_thaco` 누락) | 레벨업·스탯 향상(맷집/민첩)·직업 변경 직후에도 구 레벨의 THAC0/AC가 그대로 남아 명중률·방어력 손실 | 4개 성장 경로 모두 `recalculateAdvancementCombatStats` / `SetCreatureClass`로 즉시 AC·THAC0 재계산 (`TestAdvancementRecalculatesTHACOAndAC`) |
| **16** | [magic_effect.go](file:///workspace/muhan/internal/engine/command/magic_effect.go) | `applyMagicPowerEffect`의 `case magicPowerRestore:`가 `object` 대신 빈 `model.ObjectInstance{}`를 `magicEffectRestore`에 전달 | **`도력수박스`(`room:04111`, 7만냥, `magicPower: 9`)** 등 모든 도력 회복 물약이 주문 시전(`howCast`)으로 오판되어 **Lv 1~100 및 `무적` 전원이 음용 불가** | `magicEffectRestore(ctx, world, actor, object, resolved)`로 수정 (`TestApplyMagicPowerEffectRestorePotionForwardsObject`) |
| **17** | [formation_skills.go](file:///workspace/muhan/internal/engine/command/formation_skills.go) | `NewEightHandlerWithDeathFinalizer`(`영자팔법`)가 원본 C `src/command13.c:740-778`의 ① 몬스터 기절 쿨타임(`LT_ATTCK`, `dur=min(20, dmg/20)`) 설정을 누락하고 메시지만 출력, ② 무기 숙련도(`addprof`) 지급 누락 | 검사/무적 광역 주력기 `영자팔법`의 핵심 CC(최대 20초 몹 기절)가 **가짜 메시지**로 동작하고 숙련도 0 지급 | 피격 몹 `attack` 쿨다운 `min(20, applied/20)` 부여 및 `incrementWeaponProficiency` 연동 (`TestEightHandlerStunsMonstersAndAwardsWeaponProficiency`) |
| **18** | [control_skills.go](file:///workspace/muhan/internal/engine/command/control_skills.go) | `NewPobackHandlerWithDeathFinalizer`(`포박술`)가 ① 실패 시 시전자 기절 쿨타임(`src/command13.c:1881-1886` `LT_BEFUD`/`LT_CHRMD`) 누락, ② 성공 시 무기 숙련도(`addprof`) 누락 | 포박술 실패 페널티 미작동 및 포졸 무기 숙련도 누락 | 실패 시 시전자 `befuddled`/`charmed` 쿨다운 설정 및 성공 시 `incrementWeaponProficiency` 지급 (`TestPobackHandlerAwardsProficiencyAndFailureStunsActor`) |
| **19** | [poison_mon.go](file:///workspace/muhan/internal/engine/command/poison_mon.go) | `NewPoisonMonHandlerWithDeathFinalizer`(`독살포`)가 원본 C `src/command7.c:1495,1532-1551`의 ① `add_enm_crt`(몹 적대 등록) 누락, ② `LT_BEFUD`·`LT_SPELL` 쿨다운 설정 누락 | 독살포 사용 시 몹 반격 어그로 누락, `MBEFUD` 만료 타이머 미설정 및 몬스터 주문 봉쇄 미작동 | `advancedCombatPrimeMonsterTarget` 및 `poisonMonApplyBefuddleCooldowns`(`befuddled`/`spell`) 추가 (`TestPoisonMonHandlerPrimesEnemyAndSetsBefuddleAndSpellCooldowns`) |
| **20** | [magic_effect.go](file:///workspace/muhan/internal/engine/command/magic_effect.go), [magic_effect_agent2.go](file:///workspace/muhan/internal/engine/command/magic_effect_agent2.go), [update_active.go](file:///workspace/muhan/internal/engine/game/update_active.go) | `봉합구`(`PSILNC`), `공포`(`PFEARS`), `이혼대법`(`PCHARM`) 및 몬스터 시전 침묵·공포가 `SetCreatureCooldown`만 기록하고 `SetEffectExpiration`을 미호출 | `update_ply.go`가 실제 계산된 지속시간(예: 침묵 3600초, 이혼대법 150초, `PRMAGI` 50% 반감)을 전부 무시하고 일괄 1200초로 덮어씀 | 5개 경로 모두 `SetEffectExpiration` 동시 갱신 (`TestSilenceFearCharmSetPlayerEffectExpirations`, `TestMonsterSilenceAndFearSetPlayerEffectExpirations`) |
| **21** | [steal.go](file:///workspace/muhan/internal/engine/command/steal.go) | 몬스터 대상 `훔쳐`(`steal`) 실패 시 `"\n그가 당신을 공격합니다."`만 출력하고 `AddEnemy`·`"was_attacked"` 누락 (`src/command6.c:912` `add_enm_crt` 누락) | 도둑이 훔치기 실패해도 몬스터가 반격하지 않는 무리스크 악용 버그 | 몬스터 대상 실패 시 `advancedCombatPrimeMonsterTarget` 호출 (`TestStealHandlerFailureAddsMonsterEnemyAggro`) |
| **22** | [magic_stop.go](file:///workspace/muhan/internal/engine/command/magic_stop.go) | `혈도봉쇄`(`magic_stop`)가 몬스터 대상 `AddEnemy`·`"was_attacked"`를 전혀 호출하지 않음 (`src/command7.c:1365` `add_enm_crt` 누락) | 비선공 몬스터에게 HP 비례 피해(최대 55%) `혈도봉쇄`를 난사해도 몬스터가 반격하지 않음 | 쿨다운 통과 직후 `advancedCombatPrimeMonsterTarget` 호출 (`TestMagicStopHandlerPrimesMonsterEnemyAggro`) |
| **23** | [trap.go](file:///workspace/muhan/internal/engine/command/trap.go) | `moveTrapPitEffect`(`TRAP_PIT`)가 활성 버프 `PLEVIT`뿐 아니라 주문 습득 플래그 `"SLEVIT"`까지 검사 (`src/room.c:846` `!F_ISSET(ply_ptr, PLEVIT)` 위반) | `부양술` 책만 읽고 주문을 외우지 않아도 모든 구덩이 함정을 영구 면역 통과 | `"SLEVIT"` 제거하여 활성 `PLEVIT` 버프 시에만 구덩이 회피 (`TestMoveTrapPitTriggersWhenActorOnlyLearnedSLEVIT`) |
| **24** | [update_active.go](file:///workspace/muhan/internal/engine/game/update_active.go) | `legacyMonsterDissolveItem`(`MDISIT`)이 장착 무기(`wield` 등)를 파괴한 뒤 `RecalculateAC`만 호출하고 `RecalculateTHACO`를 미호출 | `해적`·`깡패` 등 `MDISIT` 몹에게 마법 무기가 파괴되어도 다음 회복 틱까지 파괴된 무기의 `+adjustment`/숙련도 THAC0 보너스가 잔류 | `DestroyObject` 직후 `RecalculateTHACO(targetPC.ID)` 추가 (`TestMonsterDissolveWeaponRecalculatesPlayerTHACO`) |
| **25** | [update_active.go](file:///workspace/muhan/internal/engine/game/update_active.go) | `applyDamageToPlayer`/`killPlayer`에 원본 C `src/update.c:584-596`의 **`PANGEL`(`정령소환술`) 대신 사망 부활 로직** 완전 누락, `playerRetaliate`에 `PANGEL` 정령 추가타(`src/command5.c:366-386`) 누락, `loopUpdateActiveWorld`에 `DeleteEffectExpiration` 누락 | 도술사·무적·초인의 핵심 생존기 `정령소환술`을 켜고도 치명타를 맞으면 정령 희생 없이 **즉시 사망(경험치·장비 손실)** | `tryAngelRevivePlayer` 추가(8개 `killPlayer` 경로 전원 보호 + `PANGEL` 태그·만료 삭제 + HP 풀회복) 및 `playerRetaliate` 정령 추가타 구현 (`TestMonsterKillTriggersPANGELReviveInsteadOfPlayerDeath`) |
| **26** | [attack.go](file:///workspace/muhan/internal/engine/command/attack.go), [bash.go](file:///workspace/muhan/internal/engine/command/bash.go), [defense_skills.go](file:///workspace/muhan/internal/engine/command/defense_skills.go), [utility_combat_skills.go](file:///workspace/muhan/internal/engine/command/utility_combat_skills.go), [death.go](file:///workspace/muhan/internal/world/state/death.go) | 6개 무기 파손/산산조각 경로(`attackStopForSpentWield`, `ShatterWeapon`, `bash`, `shadow`, `utilityCombat`)가 `RecalculateCreatureTHACO`를 미호출하고 `OWEARS`/`OWHELD` 태그 미제거; `PlayerDeath`도 해제된 장비의 `OWEARS`/`OWHELD` 태그 미제거(실전 `권법파티`/`검사삼호` 세이브에서 직접 발견!) | 파손/산산조각된 마법 무기의 `+adjustment` THAC0 보너스가 잔류하고, 인벤토리/바닥 아이템에 `OWEARS`/`OWHELD` 유령 태그 오염 발생 | `recalculateActorTHACOAfterWieldRemoval` 공통화 및 `death.go` `removeMetadataTags` 정리 (`TestAttackSpentWieldAndShatterRecalculateTHACOAndClearEquipTags`, `TestPlayerDeathClearsEquipTagsOnDroppedAndReturnedGear`) |
| **27** | [magic_effect_agent3.go](file:///workspace/muhan/internal/engine/command/magic_effect_agent3.go), [social_transfer_commands.go](file:///workspace/muhan/internal/engine/command/social_transfer_commands.go), [magic_buff.go](file:///workspace/muhan/internal/engine/command/magic_buff.go), [magic_effect.go](file:///workspace/muhan/internal/engine/command/magic_effect.go), [update_ply.go](file:///workspace/muhan/internal/engine/game/update_ply.go) | `enchant`(`주술`), `trans_exp`(`경험치전수`), 버프 지속시간 6종(`성현진`/`수호진`/`혼돈`/`은둔법`/`은둔감지술`/`주문감지술`), `update_ply.go` `computeTHACO`/`updateStatusExpirations`가 `Creature.Level` 구조체 필드를 무시하고 `Stats["level"]`만 조회 | `Creature.Level`만 설정된 레거시 로드 캐릭터/엔티티에서 ① Lv 60 도술사 `주술`이 `+3` 대신 `+0` 부여, ② `경험치전수` 80레벨 제한 우회 및 26~80레벨 수령량 33% 손실(`amt/30`), ③ `computeTHACO`가 Lv 0(THAC0 20)으로 계산 | `attackCreatureLevel` 및 `updatePlyCreatureLevel`로 `max(c.Level, Stats["level"])` 통일 (`TestMagicEffectEnchantUsesCreatureLevelField`, `TestTransExpHandlerUsesCreatureLevelField`, `TestComputeTHACOUsesCreatureLevelField`) |
| **28** | [crafting_class_commands.go](file:///workspace/muhan/internal/engine/command/crafting_class_commands.go) | `weaponForgePromptState.handleConfirm`(`제련`/`신제련`)이 최대 800만 냥 차감 및 무기 생성 직후 `QueueSave`/`SavePlayer` 미호출 | 고액 무기 제련 직후 서버 재시작 시 제련 결과 영속화 지연 위험 | `queueTrainPlayerSave(s.world, s.request.PlayerID, "weapon forge")` 호출 추가 |
| **29** | [drink.go](file:///workspace/muhan/internal/engine/command/drink.go) | `OSPECI` 특수 물약 `pDice == 4`(`drinkIncreaseBaseStats`)가 5대 기본 능력치 `+1` 후 `RecalculateAC`/`RecalculateTHACO` 및 `SavePlayer`를 미호출; `case 1`/`case 3`도 물약 파괴 전에 `SavePlayer`를 호출 | 능력치 영구 상승 물약 복용 직후 `constitution`/`dexterity` AC 보너스가 미반영되고, 서버 크래시 시 능력치 상승 유실 또는 `case 1/3` 물약 복제 창구 존재 | `drinkIncreaseBaseStats`에 `recalculateAdvancementCombatStats` 추가 및 `drinkDestroyCarriedPotion` 이후 `SavePlayer` 통합 (`TestDrinkSpecialStatPotionRecalculatesACTHACOAndSavesPlayer`) |
| **30** | [repair.go](file:///workspace/muhan/internal/engine/command/repair.go) | `NewRepairHandler`(`수리`)가 수리비 차감·내구도 복구·인챈트 해제 또는 수리 중 무기 파손(`DestroyCreatureInventoryObject`) 이후 `queueShopPlayerSave` 미호출 | 수리 성공/파손 직후 서버 재시작 시 골드·내구도·파손 상태 영속화 누락 위험 | 수리 성공·파손 양쪽 경로 모두 `queueShopPlayerSave(world, player.ID)` 추가 (`TestRepairHandlerQueuesPlayerSaveOnRepairAndBreak`) |
| **31** | [login.go](file:///workspace/muhan/cmd/muhan-server/login.go) | `loginSuccessResultWithExtra`가 기존 플레이어 접속 시 원본 C `src/player.c:209-210`의 `compute_ac`/`compute_thaco` 재계산을 미호출 | 구버전 버그나 스탯/장비 변경으로 stale 저장된 `armor`/`thaco`가 재접속 후에도 장비 재장착 전까지 그대로 잔류 | `loginSuccessResultWithExtra`에서 `m.world.RecalculateAC` + `RecalculateTHACO` 자동 실행 (`TestLoginExistingPlayerRecalculatesACAndTHACO`) |

### 8-2. 2차 12시간 최종 성적표 및 1차 대비 성과 비교 (`2026-12-06 13:50 ~ 2026-12-07 01:50 KST`)

| Run ID (포트) | 직업 · 구성 | 순가동 시간 | 최종 레벨 (최종 XP / 골드) | 1차 최고 대비 증가폭 | `v4.11` 46분 실측 (15방 울트라 팩토리) | 12시간 총 사망 | 주요 마일스톤 스플릿 (분) |
|---|---|---:|---|---|---|---:|---|
| **`solo_barb`** (`:14101`, `권법삼호`) | **솔로 권법가** (도깨비족) | 708.1분 (11.8h) | **🏆 Lv 65** (`1,696,332 XP` / `52,478냥` / AC 73) | **+17레벨 · 4.21배 XP** *(1차 13.2h Lv 48 / 402,775)* | Lv 62→65 (**`+337,200 XP`**, 평균 **`7,282.9`**, 피크 **`8,176.1 XP/min`**, 107킬 · **0사망 · 0도주**) | 14 | Lv10 `1.7` · Lv20 `9.6` · Lv30 `42.7` · Lv40 `91.0` · Lv50 `527.9` · Lv60 `627.8` · **Lv65 `699.2`** |
| **`solo_fighter`** (`:14102`, `검사삼호`) | **솔로 검사** (난장이족, `자객검`) | 708.0분 (11.8h) | **🏆 Lv 62** (`1,143,941 XP` / `88,543냥` = Lv 63 즉시 수련 가능!) | **+23레벨 · 6.43배 XP** *(1차 12.4h Lv 39 / 177,824)* | Lv 57→62 (**`+327,500 XP`**, 평균 **`7,088.7`**, 피크 **`8,112.0 XP/min`**, 100킬 · **0사망 · 0도주**) | **3 (최저!)** | Lv10 `2.8` · Lv20 `93.4` · Lv30 `323.3` · Lv40 `331.0` · Lv50 `550.7` · Lv60 `666.3` · **Lv62 `687.8`** |
| **`party4_barb`** (`:14100`, `권법파티`) | **4인 파티 권법가** (리더+태거+2앵커) | 708.1분 (11.8h) | **🏆 Lv 57** (`1,366,240 XP` = Lv 65 경험치 분량 / `22,469냥`) | **+21레벨 · 12.61배 XP** *(1차 7.0h Lv 36 / 108,321)* | Lv 55→57 (**`+261,580 XP`**, 평균 **`5,649.7`**, 최근 `5,231.9 XP/min`, 77킬 · **0사망**) | 13 | Lv10 `3.4` · Lv20 `11.5` · Lv30 `38.3` · Lv40 `130.1` · Lv50 `590.6` · **Lv55 `639.7`** |

- **패치 서버 안정성**: 12시간 · 3개 서버 · 12회 롤링 배포(`Batch 1 → Batch 12`) 동안 런타임 에러·패닉·경고 **0건** (1차 `savegame` 은행 미보유 에러 9,497건 및 `초왕 금위군` 리스폰 캠핑 1,892회 사망 완전 근절!).
- **엔드게임 도달 시간 재추정 (`v4.11` 실측 `7,280~8,176 XP/min` 반영)**:
  - `v4.11` 15방 무사망 울트라 팩토리가 Lv 50~74에서 **시간당 `430,000~490,000 XP` + `680,000냥`(0사망)**을 안정 실증함에 따라, Lv 1→75 구간은 초당 최적화 기준 **~5~6시간** 내에 도달 가능하며, Lv 75+ `완치수박스` 확보 후 `윷판 도`(`45k XP`)→`무적`→`대마왕 카오스`(`100k XP`, 파티 `200k XP`)로 이어지는 전체 로드맵의 신뢰도가 대폭 향상되었습니다.

### 8-3. 2차 자율 봇 알고리즘 진화 요약 (`v4.0 → v4.11`)
- **`v4.0 ~ v4.3`**: 버그 #3/#8 해금으로 `자객 사부`(`room:04179`, `MHIDDN`) 무료 `자객검` 파밍 자동화, `room:08517` 구덩이 함정 및 `room:04172/04173/04178` 경보함정 영구 우회, `t1c` 무물약 긴급 골드 복구 루프 도입.
- **`v4.4 ~ v4.8`**: 저그 구역(`armor -127` 명중 20% + `애벌레` 전멸) 실전 폐기 및 **남부 `아기늑대`/`병사`(명중 70~95%)** 전환, 점진적 `기념품점` 4→7부위 업그레이드, `쌍화탕` 자동 질병 치료, `전당포` 여분 무기 매각, Lv 50 `잠력격발`/`반탄강기` 자동 시전.
- **`v4.9 ~ v4.11`**: `world_full.json` 100-per-bank 전수 AC-보정 스캔으로 **15방 무사망 울트라 팩토리**(`갑바맨 + 아기늑대×5 + 병사×13`) 확립, `조운 자룡`(`room:05014`, Barbarian `crtKick` 173 폭딜) Lv 75 미만 배제, 0-shot 파손 무기(`"무장할 수 없습니다"`) 자동 폐기·재장착 및 전당포 일괄 매각 완성 → **전 봇 46분 0사망 · `7,089~8,176 XP/min` 신기록 달성!**

