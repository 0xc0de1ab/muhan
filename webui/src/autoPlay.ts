// Live player-like auto-play script and prompt state helpers for Muhan MUD WebUI

export type SpeedModeId = 'watch' | 'fast' | 'turbo';

export interface SpeedMode {
  id: SpeedModeId;
  label: string;
  delayMs: number;
  batchSize: number;
}

export const SPEED_MODES: Readonly<Record<SpeedModeId, SpeedMode>> = {
  watch: { id: 'watch', label: '실시간 관전', delayMs: 220, batchSize: 1 },
  fast: { id: 'fast', label: '빠른 진행', delayMs: 25, batchSize: 1 },
  turbo: { id: 'turbo', label: '고속 10만회', delayMs: 0, batchSize: 16 },
};

export const ROOM_RETURN_TO_HUB: Readonly<Record<string, string>> = {
  '무한 북쪽 거리': '남',
  '동쪽 수련장': '서',
  '무한 남쪽 시장': '북',
  '서쪽 약초원': '동',
  '지하 던전 입구': '위',
  '무한 백화점': '나가는길',
  '무한청사': '나가는길',
  '지존관': '나가는길',
};

export interface CycleCommand {
  cmd: string;
  expectsReply: boolean;
}

export const AUTO_PLAY_CYCLE: readonly CycleCommand[] = [
  { cmd: '봐', expectsReply: true },
  { cmd: '상태', expectsReply: true },
  { cmd: '인벤', expectsReply: true },
  { cmd: '접속자', expectsReply: true },
  { cmd: '어디', expectsReply: true },
  { cmd: '시간', expectsReply: true },
  { cmd: '도움말', expectsReply: true },
  { cmd: '환영', expectsReply: true },
  { cmd: '계석치무 대화', expectsReply: true },
  { cmd: '사물함 봐', expectsReply: true },
  { cmd: '게시판', expectsReply: true },
  { cmd: '게시판 142', expectsReply: true },
  { cmd: '써', expectsReply: true },
  { cmd: '모험 일지 기록', expectsReply: true },
  { cmd: '오늘도 무한 세계를 탐험하며 수련 중입니다.', expectsReply: false },
  { cmd: '.', expectsReply: true },
  { cmd: '동', expectsReply: true },
  { cmd: '수련용 목검 입어', expectsReply: true },
  { cmd: '들개 공', expectsReply: true },
  { cmd: '들개 공', expectsReply: true },
  { cmd: '들개 공', expectsReply: true },
  { cmd: '산적 공', expectsReply: true },
  { cmd: '산적 공', expectsReply: true },
  { cmd: '산적 공', expectsReply: true },
  { cmd: '산적 공', expectsReply: true },
  { cmd: '초보자 포션 주', expectsReply: true },
  { cmd: '초보자 포션 마셔', expectsReply: true },
  { cmd: '휴식', expectsReply: true },
  { cmd: '북', expectsReply: true },
  { cmd: '대장장이 대화', expectsReply: true },
  { cmd: '목검 주', expectsReply: true },
  { cmd: '목검 입', expectsReply: true },
  { cmd: '목검 벗', expectsReply: true },
  { cmd: '목검 버', expectsReply: true },
  { cmd: '서', expectsReply: true },
  { cmd: '푸른 약초 주', expectsReply: true },
  { cmd: '푸른 약초 마셔', expectsReply: true },
  { cmd: '동', expectsReply: true },
  { cmd: '남', expectsReply: true },
  { cmd: '주모 대화', expectsReply: true },
  { cmd: '가죽 갑옷 주', expectsReply: true },
  { cmd: '가죽 갑옷 입', expectsReply: true },
  { cmd: '가죽 갑옷 벗', expectsReply: true },
  { cmd: '가죽 갑옷 버', expectsReply: true },
  { cmd: '백화', expectsReply: true },
  { cmd: '강철 주', expectsReply: true },
  { cmd: '강철 입', expectsReply: true },
  { cmd: '강철 벗', expectsReply: true },
  { cmd: '강철 버', expectsReply: true },
  { cmd: '나가는길', expectsReply: true },
  { cmd: '밑', expectsReply: true },
  { cmd: '해골 공', expectsReply: true },
  { cmd: '해골 공', expectsReply: true },
  { cmd: '해골 공', expectsReply: true },
  { cmd: '해골 공', expectsReply: true },
  { cmd: '휴식', expectsReply: true },
  { cmd: '위', expectsReply: true },
  { cmd: '저장', expectsReply: true },
  { cmd: '모두 즐거운 모험 되세요! 말', expectsReply: true },
  { cmd: '수련 완료! 잡담', expectsReply: true },
];

export type PromptPhase =
  | 'unknown'
  | 'login_name'
  | 'login_password'
  | 'news_wait'
  | 'playing'
  | 'board_title'
  | 'board_body'
  | 'suicide_confirm';

const ANSI_STRIP_RE = /\u001b\[[0-9;]*m/g;

export function stripAnsi(text: string): string {
  return String(text || '').replace(ANSI_STRIP_RE, '');
}

export function detectPromptPhase(rawText: string, currentPhase: PromptPhase = 'unknown'): PromptPhase {
  const plain = stripAnsi(rawText);
  if (plain.includes('당신의 이름은 무엇입니까')) return 'login_name';
  if (
    plain.includes('암호를 넣어 주십시요') ||
    plain.includes('암호를 다시 입력하세요') ||
    plain.includes('암호를 입력해 주십시요')
  ) {
    return 'login_password';
  }
  if (plain.includes('[엔터]를 누르십시요')) return 'news_wait';
  if (plain.includes('글 제목을 입력하세요')) return 'board_title';
  if (plain.includes('본문을 입력하세요')) return 'board_body';
  if (plain.includes('정말로 자살하시겠습니까')) return 'suicide_confirm';
  if (plain.trimEnd().endsWith('>')) return 'playing';
  return currentPhase;
}

export function detectRoomName(rawText: string, currentRoom: string | null = null): string | null {
  if (!rawText.includes('[')) return currentRoom;
  const plain = stripAnsi(rawText);
  const matches = [...plain.matchAll(/\[\s*([^\[\]]+?)\s*\]/g)];
  for (let i = matches.length - 1; i >= 0; i--) {
    const candidate = matches[i][1].trim();
    if (
      candidate === '통계 무한 광장' ||
      Object.prototype.hasOwnProperty.call(ROOM_RETURN_TO_HUB, candidate)
    ) {
      return candidate;
    }
  }
  return currentRoom;
}

export interface AutoPlayStepRequest {
  phase: PromptPhase;
  currentRoom: string | null;
  cycleIndex: number;
  completedCount: number;
  targetCount: number;
}

export interface AutoPlayStepResult {
  cmd: string;
  expectsReply: boolean;
  countsTowardGoal: boolean;
  nextCycleIndex: number;
}

export function getNextAutoPlayStep({
  phase,
  currentRoom,
  cycleIndex,
  completedCount,
  targetCount,
}: AutoPlayStepRequest): AutoPlayStepResult | null {
  if (completedCount >= targetCount) {
    return null;
  }

  if (phase === 'login_name') {
    return { cmd: '인제로', expectsReply: true, countsTowardGoal: false, nextCycleIndex: 0 };
  }
  if (phase === 'login_password') {
    return { cmd: '1234', expectsReply: true, countsTowardGoal: false, nextCycleIndex: 0 };
  }
  if (phase === 'news_wait') {
    return { cmd: '', expectsReply: true, countsTowardGoal: false, nextCycleIndex: 0 };
  }
  if (phase === 'suicide_confirm') {
    return { cmd: '아니오', expectsReply: true, countsTowardGoal: false, nextCycleIndex: cycleIndex };
  }

  if (
    phase === 'playing' &&
    cycleIndex === 0 &&
    currentRoom &&
    currentRoom !== '통계 무한 광장' &&
    ROOM_RETURN_TO_HUB[currentRoom]
  ) {
    return {
      cmd: ROOM_RETURN_TO_HUB[currentRoom],
      expectsReply: true,
      countsTowardGoal: false,
      nextCycleIndex: 0,
    };
  }

  const entry = AUTO_PLAY_CYCLE[cycleIndex % AUTO_PLAY_CYCLE.length];
  if (phase === 'board_title' && entry.cmd !== '모험 일지 기록') {
    return { cmd: '!!', expectsReply: true, countsTowardGoal: false, nextCycleIndex: 0 };
  }
  if (
    phase === 'board_body' &&
    entry.cmd !== '오늘도 무한 세계를 탐험하며 수련 중입니다.' &&
    entry.cmd !== '.'
  ) {
    return { cmd: '!!', expectsReply: true, countsTowardGoal: false, nextCycleIndex: 0 };
  }

  return {
    cmd: entry.cmd,
    expectsReply: entry.expectsReply,
    countsTowardGoal: true,
    nextCycleIndex: (cycleIndex + 1) % AUTO_PLAY_CYCLE.length,
  };
}

export interface AutoPlayBatchResult {
  steps: AutoPlayStepResult[];
  nextCycleIndex: number;
  completedDelta: number;
  expectedReplies: number;
}

function isPipelineSafeStep(phase: PromptPhase, step: AutoPlayStepResult): boolean {
  return (
    phase === 'playing' &&
    step.countsTowardGoal &&
    step.expectsReply &&
    step.cmd !== '써' &&
    step.cmd !== '목매달기'
  );
}

/**
 * Collects 1..maxBatchSize consecutive commands that can safely be sent in a single WS frame
 * without crossing modal/login/board-write state boundaries.
 */
export function collectAutoPlayBatch(
  req: AutoPlayStepRequest,
  maxBatchSize: number
): AutoPlayBatchResult {
  const limit = Math.max(1, Math.min(maxBatchSize, 16));
  const steps: AutoPlayStepResult[] = [];
  let cycleIndex = req.cycleIndex;
  let completedCount = req.completedCount;
  let expectedReplies = 0;

  while (steps.length < limit) {
    const step = getNextAutoPlayStep({
      phase: req.phase,
      currentRoom: req.currentRoom,
      cycleIndex,
      completedCount,
      targetCount: req.targetCount,
    });
    if (!step) break;

    const safe = isPipelineSafeStep(req.phase, step);
    if (steps.length > 0 && !safe) break;

    steps.push(step);
    cycleIndex = step.nextCycleIndex;
    if (step.countsTowardGoal) completedCount++;
    if (step.expectsReply) expectedReplies++;

    if (!safe || cycleIndex === 0) break;
  }

  return {
    steps,
    nextCycleIndex: cycleIndex,
    completedDelta: completedCount - req.completedCount,
    expectedReplies,
  };
}
