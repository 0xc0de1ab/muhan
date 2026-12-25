import test from 'node:test';
import assert from 'node:assert/strict';
import { MudWorld } from './mudEngine.ts';

function createClient(world: MudWorld) {
  const output: string[] = [];
  let closed = false;
  const sessionId = world.attachSession({
    send: (text) => output.push(text),
    close: () => {
      closed = true;
      world.detachSession(sessionId);
    },
  });

  return {
    sessionId,
    output,
    isClosed: () => closed,
    send: (line: string) => world.handleLine(sessionId, line),
    last: () => output[output.length - 1] ?? '',
    all: () => output.join(''),
  };
}

test('default account login enters 통계 무한 광장 and supports quick commands', () => {
  const world = new MudWorld();
  const client = createClient(world);

  assert.match(client.last(), /당신의 이름은 무엇입니까/);

  client.send('인제로');
  assert.match(client.last(), /암호를 넣어 주십시요/);

  client.send('1234');
  assert.match(client.last(), /무한에 접속했습니다/);
  assert.match(client.last(), /\[엔터\]를 누르십시요/);

  client.send('');
  assert.match(client.last(), /통계 무한 광장/);

  client.send('상태');
  assert.match(client.last(), /캐릭터 상태/);
  assert.match(client.last(), /인제로/);

  client.send('인벤');
  assert.match(client.last(), /수련용 목검/);

  client.send('접속자');
  assert.match(client.last(), /접속자 \(1명\)/);

  client.send('저장');
  assert.match(client.last(), /저장되었습니다/);
});

test('directional navigation, combat, item pickup, and flee work end to end', () => {
  const world = new MudWorld();
  const client = createClient(world);

  client.send('인제로');
  client.send('1234');
  client.send('');

  client.send('동');
  assert.match(client.last(), /동쪽 수련장/);
  assert.match(client.last(), /들개/);

  client.send('수련용 목검 입어');
  assert.match(client.last(), /무장했습니다/);

  client.send('들개 공격');
  assert.match(client.last(), /피해를 입혔습니다/);

  client.send('초보자 포션 주워');
  assert.match(client.last(), /주웠습니다/);

  client.send('도망');
  assert.match(client.last(), /통계 무한 광장/);
});

test('new character creation flow creates a playable character', () => {
  const world = new MudWorld();
  const client = createClient(world);

  client.send('홍길동');
  assert.match(client.last(), /새 캐릭터를 만드시겠습니까/);

  client.send('예');
  client.send('');
  client.send('남자');
  client.send('4');
  client.send('12 10 12 10 10');
  client.send('2');
  client.send('선함');
  client.send('7');
  client.send('pass123');
  assert.match(client.last(), /무한에 접속했습니다/);

  client.send('');
  assert.match(client.last(), /통계 무한 광장/);
  assert.equal(world.getStats().onlinePlayers, 1);
  assert.equal(world.getStats().registeredPlayers, 2);
});

test('wrong password disconnects after 3 attempts and suicide confirmation protects default account', () => {
  const world = new MudWorld();
  const c1 = createClient(world);

  c1.send('인제로');
  c1.send('wrong1');
  c1.send('wrong2');
  c1.send('wrong3');
  assert.equal(c1.isClosed(), true);

  const c2 = createClient(world);
  c2.send('인제로');
  c2.send('1234');
  c2.send('');
  c2.send('목매달기');
  assert.match(c2.last(), /정말로 자살하시겠습니까/);
  c2.send('예');
  assert.match(c2.last(), /보호되어 삭제할 수 없습니다/);
  assert.equal(c2.isClosed(), false);
});

test('NFD Hangul and quoted login names match existing user and blank password does not disconnect', () => {
  const world = new MudWorld();

  const c1 = createClient(world);
  c1.send('인제로'.normalize('NFD'));
  assert.match(c1.last(), /암호를 넣어 주십시요/);
  c1.send('');
  assert.equal(c1.isClosed(), false);
  assert.match(c1.last(), /암호를 입력해 주십시요/);
  c1.send('1234');
  assert.match(c1.last(), /무한에 접속했습니다/);

  const c2 = createClient(world);
  c2.send('"인제로"');
  assert.match(c2.last(), /암호를 넣어 주십시요/);
});

test('prefix commands disambiguate by target object type (e.g. "강철 주" -> 주워 vs 주다)', () => {
  const world = new MudWorld();
  const client = createClient(world);

  client.send('인제로');
  client.send('1234');
  client.send('');

  // Move to 무한 백화점 using exit prefix ("백화")
  client.send('백화');
  assert.match(client.last(), /무한 백화점/);
  assert.match(client.last(), /강철 검/);

  // "강철 주": prefix "주" matches 주워 (room_item) and 주다 (inventory_item+NPC);
  // since 강철 검 is on the floor, only 주워 is compatible -> executes immediately!
  client.send('강철 주');
  assert.match(client.last(), /강철 검을\(를\) 주웠습니다/);

  // "강철 입": prefix "입" matches 입어 (inventory_equip) -> equips immediately!
  client.send('강철 입');
  assert.match(client.last(), /강철 검을\(를\) 무장했습니다/);

  // "강철 벗": prefix "벗" matches 벗어 (equipped_item) -> unequips immediately!
  client.send('강철 벗');
  assert.match(client.last(), /강철 검을\(를\) 해제했습니다/);

  // Return to 통계 무한 광장 (has NPC 계석치무) and run "강철 주":
  // now 강철 검 is in inventory (not on floor) and NPC is present -> only 주다 is compatible!
  client.send('나가는길');
  assert.match(client.last(), /통계 무한 광장/);
  client.send('강철 주');
  assert.match(client.last(), /계석치무에게 강철 검을\(를\) 건네주었습니다/);

  // Prefix combat and ambiguous no-arg prefix ("도" -> 도움말 vs 도망)
  client.send('동');
  client.send('들개 공');
  assert.match(client.last(), /들개에게 .* 피해를 입혔습니다/);

  client.send('도');
  assert.match(client.last(), /명령어가 모호합니다/);
  assert.match(client.last(), /도움말/);
  assert.match(client.last(), /도망/);

  // Unique no-arg prefix ("상" -> 상태)
  client.send('상');
  assert.match(client.last(), /캐릭터 상태/);
});

test('duplicate login disconnects existing session and prevents duplicate online players', () => {
  const world = new MudWorld();
  const c1 = createClient(world);
  c1.send('인제로');
  c1.send('1234');
  c1.send('');
  assert.equal(world.getStats().onlinePlayers, 1);

  const c2 = createClient(world);
  c2.send('인제로');
  c2.send('1234');
  assert.equal(c1.isClosed(), true);
  assert.match(c1.last(), /다른 곳에서 접속하여 기존 연결을 종료합니다/);

  c2.send('');
  assert.equal(world.getStats().onlinePlayers, 1);
  c2.send('접속자');
  assert.match(c2.last(), /접속자 \(1명\)/);
});

test('board posts stay bounded at 100 and oversized commands do not crash or leak', () => {
  const world = new MudWorld();
  const client = createClient(world);
  client.send('인제로');
  client.send('1234');
  client.send('');

  for (let i = 0; i < 110; i++) {
    client.send('써');
    client.send(`제목 ${i} ${'가'.repeat(120)}`);
    client.send(`본문 ${i} ${'나'.repeat(300)}`);
    client.send('.');
  }
  assert.equal(world.getStats().boardPosts, 100);

  // Oversized chat command is safely capped
  client.send(`${'다'.repeat(5000)} 말`);
  assert.equal(client.isClosed(), false);
  assert.match(client.last(), /무슨 말인지|말합니다/);
});

test('exact item match resolves "목검 주" in 무한 북쪽 거리 without ambiguity', () => {
  const world = new MudWorld();
  const client = createClient(world);
  client.send('인제로');
  client.send('1234');
  client.send('');

  client.send('북');
  assert.match(client.last(), /무한 북쪽 거리/);
  // Floor has exact "목검", inventory has "수련용 목검", NPC "대장장이" is present
  client.send('목검 주');
  assert.match(client.last(), /목검을\(를\) 주웠습니다/);
  assert.doesNotMatch(client.last(), /명령어가 모호합니다/);
});

test('2,000-command gameplay soak test runs cleanly with bounded memory and progressive XP', () => {
  const world = new MudWorld();
  let lastMsg = '';
  const sessionId = world.attachSession({
    send: (text) => {
      lastMsg = text;
    },
    close: () => world.detachSession(sessionId),
  });

  world.handleLine(sessionId, '인제로');
  world.handleLine(sessionId, '1234');
  world.handleLine(sessionId, '');

  const cycle = [
    '봐',
    '상태',
    '인벤',
    '접속자',
    '어디',
    '시간',
    '도움말',
    '환영',
    '계석치무 대화',
    '사물함 봐',
    '게시판',
    '게시판 142',
    '써',
    '소크 테스트 글',
    '2000회 자동 테스트 본문입니다.',
    '.',
    '동',
    '수련용 목검 입어',
    '들개 공',
    '들개 공',
    '들개 공',
    '산적 공',
    '산적 공',
    '산적 공',
    '산적 공',
    '휴식',
    '북',
    '대장장이 대화',
    '목검 주',
    '목검 입',
    '목검 벗',
    '목검 버',
    '서',
    '푸른 약초 주',
    '푸른 약초 마셔',
    '동',
    '남',
    '주모 대화',
    '가죽 갑옷 주',
    '가죽 갑옷 입',
    '가죽 갑옷 벗',
    '가죽 갑옷 버',
    '백화',
    '강철 주',
    '강철 입',
    '강철 벗',
    '강철 버',
    '나가는길',
    '밑',
    '해골 공',
    '해골 공',
    '해골 공',
    '해골 공',
    '휴식',
    '위',
    '저장',
    '안녕하세요 말',
    '테스트 잡담',
  ];

  let unknownCount = 0;
  let ambiguousCount = 0;
  const startMs = performance.now();

  for (let i = 0; i < 2000; i++) {
    const cmd = cycle[i % cycle.length];
    world.handleLine(sessionId, cmd);
    if (lastMsg.includes('무슨 말인지 모르겠습니다')) unknownCount++;
    if (lastMsg.includes('명령어가 모호합니다')) ambiguousCount++;
  }

  const elapsedMs = performance.now() - startMs;
  world.handleLine(sessionId, '상태');

  assert.equal(unknownCount, 0, 'expected 0 unknown commands during 2,000-command soak');
  assert.equal(ambiguousCount, 0, 'expected 0 ambiguous commands during 2,000-command soak');
  assert.ok(world.getStats().boardPosts <= 100, 'board posts must stay capped at 100');
  assert.ok(elapsedMs < 1500, `expected 2,000 commands to run fast, took ${elapsedMs.toFixed(1)}ms`);

  // Verify progressive XP/level (not runaway level 80+)
  const plainStatus = lastMsg.replace(/\u001b\[[0-9;]*m/g, '');
  const levelMatch = plainStatus.match(/레벨:\s*(\d+)\s+경험치:\s*(\d+)\/(\d+)/);
  assert.ok(levelMatch, `expected status line in output: ${plainStatus}`);
  const level = Number(levelMatch[1]);
  const xp = Number(levelMatch[2]);
  const nextXp = Number(levelMatch[3]);
  assert.ok(level >= 5 && level <= 25, `expected realistic progressive level, got ${level}`);
  assert.ok(xp < nextXp, `expected leftover xp (${xp}) < nextLevelXp (${nextXp})`);
});

test('player defeat revives at 통계 무한 광장 with half max HP', () => {
  const world = new MudWorld();
  const client = createClient(world);
  // Create a low-STR character (5 10 5 10 10) so 해골 전사 defeats them before they can kill it
  client.send('약한이');
  client.send('예');
  client.send('');
  client.send('남자');
  client.send('5');
  client.send('5 10 5 10 10');
  client.send('1');
  client.send('선함');
  client.send('7');
  client.send('pass123');
  client.send('');

  client.send('밑');
  assert.match(client.last(), /지하 던전 입구/);

  let revived = false;
  for (let i = 0; i < 15; i++) {
    client.send('해골 공격');
    if (client.last().includes('쓰러졌습니다')) {
      revived = true;
      break;
    }
  }
  assert.equal(revived, true, 'expected player to be defeated by 해골 전사');
  assert.match(client.last(), /통계 무한 광장/);
});

test('ANSI escape injection is stripped and consumable floor potions respawn on re-entry', () => {
  const world = new MudWorld();
  const client = createClient(world);
  client.send('인제로');
  client.send('1234');
  client.send('');

  // ANSI escape sequences in user input must be stripped
  client.send('\u001b[31m가짜경고\u001b[0m 잡담');
  assert.equal(client.last().includes('\u001b[31m가짜경고'), false);
  assert.match(client.last(), /가짜경고/);

  // Consumable floor potion respawns when re-entering the herb garden
  client.send('서');
  client.send('푸른 약초 주');
  assert.match(client.last(), /주웠습니다/);
  client.send('푸른 약초 마셔');
  assert.match(client.last(), /복용했습니다/);
  client.send('동');
  client.send('서');
  assert.match(client.last(), /푸른 약초/);
});

test('20,000-command soak test caps level 127 XP at MAX and keeps board/latency bounded', () => {
  const world = new MudWorld();
  let lastMsg = '';
  const sessionId = world.attachSession({
    send: (text) => {
      lastMsg = text;
    },
    close: () => world.detachSession(sessionId),
  });

  world.handleLine(sessionId, '인제로');
  world.handleLine(sessionId, '1234');
  world.handleLine(sessionId, '');

  const cycle = [
    '봐', '상태', '인벤', '접속자', '어디', '시간', '도움말', '환영',
    '게시판', '써', '장기 부하 글', '본문', '.',
    '동', '수련용 목검 입어', '산적 공', '산적 공', '산적 공', '산적 공', '휴식',
    '북', '목검 주', '목검 입', '목검 벗', '목검 버',
    '서', '푸른 약초 주', '푸른 약초 마셔', '동',
    '밑', '해골 공', '해골 공', '해골 공', '해골 공', '휴식', '위', '저장',
  ];

  let unknownCount = 0;
  let ambiguousCount = 0;
  const startMs = performance.now();
  for (let i = 0; i < 20000; i++) {
    world.handleLine(sessionId, cycle[i % cycle.length]);
    if (lastMsg.includes('무슨 말인지 모르겠습니다')) unknownCount++;
    if (lastMsg.includes('명령어가 모호합니다')) ambiguousCount++;
  }
  const elapsedMs = performance.now() - startMs;

  assert.equal(unknownCount, 0);
  assert.equal(ambiguousCount, 0);
  assert.equal(world.getStats().boardPosts, 100);
  assert.ok(elapsedMs < 2500, `expected 20,000 commands < 2500ms, took ${elapsedMs.toFixed(1)}ms`);

  // Verify board display is bounded to recent 20 posts
  world.handleLine(sessionId, '게시판');
  assert.match(lastMsg, /최근 20건 표시 \/ 전체 100건/);

  // Push to level 127 and confirm XP shows MAX instead of overflowing
  world.handleLine(sessionId, '동');
  for (let i = 0; i < 15000; i++) {
    world.handleLine(sessionId, '산적 공');
  }
  world.handleLine(sessionId, '상태');
  const plainStatus = lastMsg.replace(/\u001b\[[0-9;]*m/g, '');
  assert.match(plainStatus, /레벨:\s*127\s+경험치:\s*MAX/);
});





