import test from 'node:test';
import assert from 'node:assert/strict';
import { MudWorld } from './mudEngine.ts';
import {
  collectAutoPlayBatch,
  detectPromptPhase,
  detectRoomName,
  getNextAutoPlayStep,
  type PromptPhase,
} from '../webui/src/autoPlay.ts';

test('autoPlay batch pipelining logs in automatically and completes 100,000 live commands with 0 errors', () => {
  const world = new MudWorld();
  let phase: PromptPhase = 'unknown';
  let currentRoom: string | null = null;
  let unknownCount = 0;
  let ambiguousCount = 0;
  let lastOutput = '';

  const sessionId = world.attachSession({
    send: (text) => {
      lastOutput = text;
      phase = detectPromptPhase(text, phase);
      currentRoom = detectRoomName(text, currentRoom);
      if (text.includes('무슨 말인지 모르겠습니다')) unknownCount++;
      if (text.includes('명령어가 모호합니다')) ambiguousCount++;
    },
    close: () => world.detachSession(sessionId),
  });

  assert.equal(phase, 'login_name');

  let cycleIndex = 0;
  let completedCount = 0;
  const targetCount = 100000;
  let guard = 0;
  const startMs = performance.now();

  while (completedCount < targetCount && guard < targetCount + 100) {
    guard++;
    const batch = collectAutoPlayBatch(
      {
        phase,
        currentRoom,
        cycleIndex,
        completedCount,
        targetCount,
      },
      10
    );
    assert.ok(batch.steps.length > 0, 'expected non-empty batch');
    cycleIndex = batch.nextCycleIndex;
    completedCount += batch.completedDelta;
    for (const step of batch.steps) {
      world.handleLine(sessionId, step.cmd);
    }
  }

  const elapsedMs = performance.now() - startMs;
  world.handleLine(sessionId, '상태');
  const plainStatus = lastOutput.replace(/\u001b\[[0-9;]*m/g, '');

  assert.equal(completedCount, 100000);
  assert.equal(unknownCount, 0);
  assert.equal(ambiguousCount, 0);
  assert.equal(world.getStats().boardPosts, 100);
  assert.match(plainStatus, /레벨:\s*127\s+경험치:\s*MAX/);
  assert.ok(elapsedMs < 6000, `expected 100,000 commands < 6000ms, took ${elapsedMs.toFixed(1)}ms`);
});

test('collectAutoPlayBatch stops before modal board write command and returns to hub safely', () => {
  // Index 10 is 게시판, 11 is 게시판 142, 12 is 써 -> batch must stop at length 2 before 써!
  const batch = collectAutoPlayBatch(
    {
      phase: 'playing',
      currentRoom: '통계 무한 광장',
      cycleIndex: 10,
      completedCount: 10,
      targetCount: 100,
    },
    10
  );
  assert.deepEqual(
    batch.steps.map((s) => s.cmd),
    ['게시판', '게시판 142']
  );

  // Next call gets '써' alone as a 1-item batch
  const writeBatch = collectAutoPlayBatch(
    {
      phase: 'playing',
      currentRoom: '통계 무한 광장',
      cycleIndex: 12,
      completedCount: 12,
      targetCount: 100,
    },
    10
  );
  assert.deepEqual(
    writeBatch.steps.map((s) => s.cmd),
    ['써']
  );

  const stepFromNorth = getNextAutoPlayStep({
    phase: 'playing',
    currentRoom: '무한 북쪽 거리',
    cycleIndex: 0,
    completedCount: 0,
    targetCount: 10,
  });
  assert.equal(stepFromNorth?.cmd, '남');
  assert.equal(stepFromNorth?.countsTowardGoal, false);

  const stepFromBoard = getNextAutoPlayStep({
    phase: 'board_title',
    currentRoom: '통계 무한 광장',
    cycleIndex: 0,
    completedCount: 0,
    targetCount: 10,
  });
  assert.equal(stepFromBoard?.cmd, '!!');
  assert.equal(stepFromBoard?.countsTowardGoal, false);
});
