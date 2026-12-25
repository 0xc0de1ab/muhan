import type { PlayerRecord, Room } from './mudEngine.ts';

export type CommandId =
  | 'move'
  | 'look'
  | 'status'
  | 'inventory'
  | 'who'
  | 'save'
  | 'help'
  | 'welcome'
  | 'rest'
  | 'flee'
  | 'suicide'
  | 'time'
  | 'where'
  | 'talk'
  | 'say'
  | 'chat'
  | 'board_write'
  | 'board_read'
  | 'attack'
  | 'get'
  | 'drop'
  | 'give'
  | 'equip'
  | 'unequip'
  | 'drink'
  | 'quit';

export type TargetType =
  | 'none'
  | 'exit'
  | 'room_item'
  | 'inventory_item'
  | 'inventory_equip'
  | 'equipped_item'
  | 'inventory_potion'
  | 'monster'
  | 'npc'
  | 'lookable'
  | 'board_post'
  | 'text';

export interface CommandSpec {
  id: CommandId;
  primaryName: string;
  names: readonly string[];
  targetTypes: readonly TargetType[];
  requiresNpcInRoom?: boolean;
}

export const DIRECTION_ALIASES: Record<string, string> = {
  동: '동',
  동쪽: '동',
  e: '동',
  east: '동',
  서: '서',
  서쪽: '서',
  w: '서',
  west: '서',
  남: '남',
  남쪽: '남',
  s: '남',
  south: '남',
  북: '북',
  북쪽: '북',
  n: '북',
  north: '북',
  위: '위',
  위쪽: '위',
  u: '위',
  up: '위',
  밑: '밑',
  아래: '밑',
  d: '밑',
  down: '밑',
};

export const COMMAND_SPECS: readonly CommandSpec[] = [
  { id: 'move', primaryName: '가', names: ['가', '이동', 'go'], targetTypes: ['exit'] },
  { id: 'look', primaryName: '봐', names: ['봐', '살펴봐', 'look'], targetTypes: ['none', 'lookable'] },
  { id: 'status', primaryName: '상태', names: ['상태', '점수', '정보', 'stat', 'status'], targetTypes: ['none'] },
  {
    id: 'inventory',
    primaryName: '인벤',
    names: ['인벤', '인벤토리', '소지', '소지품', '장비', 'inv', 'inventory'],
    targetTypes: ['none'],
  },
  { id: 'who', primaryName: '접속자', names: ['접속자', '누구', 'who'], targetTypes: ['none'] },
  { id: 'save', primaryName: '저장', names: ['저장', 'save'], targetTypes: ['none'] },
  { id: 'help', primaryName: '도움말', names: ['도움말', '도움', 'help'], targetTypes: ['none', 'text'] },
  { id: 'welcome', primaryName: '환영', names: ['환영', 'welcome'], targetTypes: ['none'] },
  { id: 'rest', primaryName: '휴식', names: ['휴식', '회복', '쉬어', 'rest'], targetTypes: ['none'] },
  { id: 'flee', primaryName: '도망', names: ['도망', 'flee'], targetTypes: ['none'] },
  { id: 'suicide', primaryName: '목매달기', names: ['목매달기', '자살', '자살신청'], targetTypes: ['none'] },
  { id: 'time', primaryName: '시간', names: ['시간'], targetTypes: ['none'] },
  { id: 'where', primaryName: '어디', names: ['어디'], targetTypes: ['none'] },
  { id: 'talk', primaryName: '대화', names: ['대화', 'talk'], targetTypes: ['none', 'npc'] },
  { id: 'say', primaryName: '말', names: ['말', 'say'], targetTypes: ['text'] },
  { id: 'chat', primaryName: '잡담', names: ['잡담', 'chat'], targetTypes: ['text'] },
  { id: 'board_write', primaryName: '써', names: ['써', '글쓰기'], targetTypes: ['none'] },
  { id: 'board_read', primaryName: '게시판', names: ['게시판', '읽어'], targetTypes: ['none', 'board_post'] },
  { id: 'attack', primaryName: '공격', names: ['공격', '때려', 'attack', 'kill'], targetTypes: ['monster'] },
  { id: 'get', primaryName: '주워', names: ['주워', '집어', 'get'], targetTypes: ['room_item'] },
  { id: 'drop', primaryName: '버려', names: ['버려', 'drop'], targetTypes: ['inventory_item'] },
  {
    id: 'give',
    primaryName: '주다',
    names: ['주다', '줘', '건네', 'give'],
    targetTypes: ['inventory_item'],
    requiresNpcInRoom: true,
  },
  { id: 'equip', primaryName: '입어', names: ['입어', '무장', '착용', 'equip', 'wear'], targetTypes: ['inventory_equip'] },
  { id: 'unequip', primaryName: '벗어', names: ['벗어', '해제', 'unequip'], targetTypes: ['equipped_item'] },
  { id: 'drink', primaryName: '마셔', names: ['마셔', '먹어', 'drink', 'use'], targetTypes: ['inventory_potion'] },
  { id: 'quit', primaryName: '종료', names: ['종료', '끝', 'quit', 'exit'], targetTypes: ['none'] },
];

export type CommandResolution =
  | { kind: 'resolved'; commandId: CommandId; target: string; tokens: string[] }
  | { kind: 'ambiguous'; candidates: string[] }
  | { kind: 'unknown' };

function normalizeToken(token: string): string {
  return token.toLowerCase();
}

function findExitMatch(room: Room, rawTarget: string): string | null {
  const mapped = DIRECTION_ALIASES[normalizeToken(rawTarget)] ?? DIRECTION_ALIASES[rawTarget] ?? rawTarget;
  if (room.exits[mapped]) return mapped;
  const prefixMatches = Object.keys(room.exits).filter((exit) => exit.startsWith(mapped));
  if (prefixMatches.length === 1) return prefixMatches[0];
  return null;
}

function scoreNameMatch(name: string, target: string): number {
  if (name === target) return 3;
  if (name.startsWith(target)) return 2;
  if (name.includes(target)) return 1;
  return 0;
}

function bestNameScore(names: readonly string[], target: string): number {
  let best = 0;
  for (let i = 0; i < names.length; i++) {
    const score = scoreNameMatch(names[i], target);
    if (score > best) best = score;
    if (best === 3) break;
  }
  return best;
}

function scoreConcreteTarget(spec: CommandSpec, target: string, player: PlayerRecord, room: Room): number {
  if (!target) {
    return spec.targetTypes.includes('none') ? 3 : 0;
  }
  if (spec.requiresNpcInRoom && room.npcs.length === 0) {
    return 0;
  }

  let best = 0;
  for (const type of spec.targetTypes) {
    let score = 0;
    switch (type) {
      case 'exit': {
        const mapped = DIRECTION_ALIASES[normalizeToken(target)] ?? DIRECTION_ALIASES[target] ?? target;
        if (room.exits[mapped]) score = 3;
        else if (findExitMatch(room, target) !== null) score = 2;
        break;
      }
      case 'room_item':
        score = bestNameScore(
          room.items
            .filter((item) => item.kind !== 'container' && item.kind !== 'misc')
            .map((item) => item.name),
          target
        );
        break;
      case 'inventory_item':
        score = bestNameScore(
          player.inventory.map((item) => item.name),
          target
        );
        break;
      case 'inventory_equip':
        score = bestNameScore(
          player.inventory
            .filter((item) => item.kind === 'weapon' || item.kind === 'armor')
            .map((item) => item.name),
          target
        );
        break;
      case 'equipped_item': {
        const equippedNames: string[] = [];
        if (player.equippedWeapon) equippedNames.push(player.equippedWeapon.name);
        if (player.equippedArmor) equippedNames.push(player.equippedArmor.name);
        score = bestNameScore(equippedNames, target);
        break;
      }
      case 'inventory_potion':
        score = bestNameScore(
          player.inventory.filter((item) => item.kind === 'potion').map((item) => item.name),
          target
        );
        break;
      case 'monster':
        score = bestNameScore(
          room.monsters.map((monster) => monster.name),
          target
        );
        break;
      case 'npc':
        score = bestNameScore(
          room.npcs.map((npc) => npc.name),
          target
        );
        break;
      case 'lookable':
        score = Math.max(
          bestNameScore(room.npcs.map((n) => n.name), target),
          bestNameScore(room.monsters.map((m) => m.name), target),
          bestNameScore(room.items.map((i) => i.name), target),
          bestNameScore(player.inventory.map((i) => i.name), target)
        );
        break;
      case 'board_post':
        if (target === '게시판' || /\d+/.test(target)) score = 3;
        break;
      case 'none':
      case 'text':
        break;
    }
    if (score > best) best = score;
  }
  return best;
}

function findExactSpec(verb: string): CommandSpec | null {
  const lower = normalizeToken(verb);
  for (const spec of COMMAND_SPECS) {
    if (spec.names.some((name) => normalizeToken(name) === lower)) {
      return spec;
    }
  }
  return null;
}

function findPrefixSpecs(verb: string): CommandSpec[] {
  const lower = normalizeToken(verb);
  if (!lower) return [];
  const matches: CommandSpec[] = [];
  for (const spec of COMMAND_SPECS) {
    if (spec.names.some((name) => normalizeToken(name).startsWith(lower))) {
      matches.push(spec);
    }
  }
  return matches;
}

function resolvePrefixPair(
  verb: string,
  target: string,
  tokens: string[],
  player: PlayerRecord,
  room: Room
): CommandResolution | null {
  const prefixCandidates = findPrefixSpecs(verb);
  if (prefixCandidates.length === 0) return null;

  if (!target) {
    const noArgCandidates = prefixCandidates.filter((spec) => spec.targetTypes.includes('none'));
    if (noArgCandidates.length === 1) {
      return { kind: 'resolved', commandId: noArgCandidates[0].id, target: '', tokens };
    }
    if (noArgCandidates.length > 1) {
      return { kind: 'ambiguous', candidates: noArgCandidates.map((s) => s.primaryName) };
    }
    if (prefixCandidates.length === 1) {
      return { kind: 'resolved', commandId: prefixCandidates[0].id, target: '', tokens };
    }
    return { kind: 'ambiguous', candidates: prefixCandidates.map((s) => s.primaryName) };
  }

  // Score prefix candidates by concrete target-type specificity (exact > prefix > substring)
  let topScore = 0;
  let topMatches: CommandSpec[] = [];
  for (const spec of prefixCandidates) {
    const score = scoreConcreteTarget(spec, target, player, room);
    if (score <= 0) continue;
    if (score > topScore) {
      topScore = score;
      topMatches = [spec];
    } else if (score === topScore) {
      topMatches.push(spec);
    }
  }
  if (topMatches.length === 1) {
    return { kind: 'resolved', commandId: topMatches[0].id, target, tokens };
  }
  if (topMatches.length > 1) {
    return { kind: 'ambiguous', candidates: topMatches.map((s) => s.primaryName) };
  }

  // Next, check free-form text commands or room-eligible target-taking commands
  const textMatches = prefixCandidates.filter((spec) => spec.targetTypes.includes('text'));
  if (textMatches.length === 1 && prefixCandidates.length === 1) {
    return { kind: 'resolved', commandId: textMatches[0].id, target, tokens };
  }

  const eligibleTargetSpecs = prefixCandidates.filter(
    (spec) =>
      spec.targetTypes.some((t) => t !== 'none') &&
      (!spec.requiresNpcInRoom || room.npcs.length > 0)
  );
  if (eligibleTargetSpecs.length === 1) {
    return { kind: 'resolved', commandId: eligibleTargetSpecs[0].id, target, tokens };
  }
  if (eligibleTargetSpecs.length > 1) {
    return { kind: 'ambiguous', candidates: eligibleTargetSpecs.map((s) => s.primaryName) };
  }

  return null;
}

export function resolveCommand(input: string, player: PlayerRecord, room: Room): CommandResolution {
  const trimmed = input.trim();
  if (!trimmed) return { kind: 'unknown' };

  // 1. Direct directional alias or exact room exit name
  const dirAlias = DIRECTION_ALIASES[normalizeToken(trimmed)] ?? DIRECTION_ALIASES[trimmed];
  if (dirAlias) {
    return { kind: 'resolved', commandId: 'move', target: dirAlias, tokens: [trimmed] };
  }
  if (room.exits[trimmed]) {
    return { kind: 'resolved', commandId: 'move', target: trimmed, tokens: [trimmed] };
  }

  const tokens = trimmed.split(/\s+/);
  const first = tokens[0];
  const last = tokens[tokens.length - 1];

  // 2. Quote speech shortcuts: "안녕 / '안녕 / 안녕 " / 안녕 '
  if (last === '"' || last === "'") {
    return { kind: 'resolved', commandId: 'say', target: tokens.slice(0, -1).join(' '), tokens };
  }
  if (first.startsWith('"') || first.startsWith("'")) {
    return { kind: 'resolved', commandId: 'say', target: trimmed.slice(1).trim(), tokens };
  }

  // 3. Board read combinations such as "게시판 142 읽어" or "142 게시판"
  if (tokens.includes('게시판') && (last === '읽어' || first === '게시판' || last === '게시판')) {
    return { kind: 'resolved', commandId: 'board_read', target: trimmed, tokens };
  }

  // 4. Exact verb match (legacy verb-final first, then verb-first)
  if (tokens.length === 1) {
    const exactSingle = findExactSpec(first);
    if (exactSingle) {
      return { kind: 'resolved', commandId: exactSingle.id, target: '', tokens };
    }
  } else {
    const exactFinal = findExactSpec(last);
    if (exactFinal) {
      return {
        kind: 'resolved',
        commandId: exactFinal.id,
        target: tokens.slice(0, -1).join(' '),
        tokens,
      };
    }
    const exactFirst = findExactSpec(first);
    if (exactFirst) {
      return {
        kind: 'resolved',
        commandId: exactFirst.id,
        target: tokens.slice(1).join(' '),
        tokens,
      };
    }
  }

  // 5. Prefix verb match with target-type disambiguation (verb-final first, then verb-first)
  if (tokens.length === 1) {
    const singlePrefix = resolvePrefixPair(first, '', tokens, player, room);
    if (singlePrefix) return singlePrefix;

    // Fallback: unique room exit prefix (e.g. "백화" -> "백화점")
    const exitMatch = findExitMatch(room, first);
    if (exitMatch) {
      return { kind: 'resolved', commandId: 'move', target: exitMatch, tokens };
    }
    return { kind: 'unknown' };
  }

  const finalPrefix = resolvePrefixPair(last, tokens.slice(0, -1).join(' '), tokens, player, room);
  if (finalPrefix) return finalPrefix;

  const firstPrefix = resolvePrefixPair(first, tokens.slice(1).join(' '), tokens, player, room);
  if (firstPrefix) return firstPrefix;

  return { kind: 'unknown' };
}
