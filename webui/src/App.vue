<script setup>
import { ref, shallowRef, computed, onMounted, onBeforeUnmount } from 'vue'
import {
  SPEED_MODES,
  collectAutoPlayBatch,
  detectPromptPhase,
  detectRoomName,
} from './autoPlay.ts'

const MAX_LOGS = 500
const MAX_HISTORY = 200
const PRESET_COUNTS = [2000, 20000, 100000]
const SPEED_LIST = [SPEED_MODES.watch, SPEED_MODES.fast, SPEED_MODES.turbo]

// Reactive state
const serverUrl = ref('ws://127.0.0.1:4041')
const logs = shallowRef([])
const commandInput = ref('')
const isConnected = ref(false)
const isConnecting = ref(false)
const terminalBody = ref(null)
const showSettings = ref(false)
const useScanlines = ref(true)

// Live Auto-Play state
const autoTarget = ref(100000)
const autoSpeed = ref('watch')
const autoRunning = ref(false)
const autoPaused = ref(false)
const autoCompleted = ref(0)
const autoCurrentCmd = ref('')
const autoUnknown = ref(0)
const autoAmbiguous = ref(0)
const autoElapsedSec = ref(0)
const autoCmdPerSec = ref(0)
const autoDoneSummary = ref('')

const autoPercent = computed(() => {
  if (autoTarget.value <= 0) return 0
  return Math.min(100, Math.round((autoCompleted.value / autoTarget.value) * 100))
})

// Command history
const commandHistory = ref([])
const historyIndex = ref(-1)

// WebSocket instance & internal counters
let socket = null
let nextLogId = 1
let pendingLogs = []
let flushRafId = null
let scrollRafId = null

// Auto-play internal runtime (non-reactive hot path)
let promptPhase = 'unknown'
let currentRoom = null
let autoCycleIndex = 0
let autoCompletedRaw = 0
let autoUnknownRaw = 0
let autoAmbiguousRaw = 0
let autoCurrentCmdRaw = ''
let autoStartedAt = 0
let autoInFlightReplies = 0
let autoFinalStatusPending = false
let autoStepTimer = null
let autoHudRafId = null

// ASCII welcome banner
const asciiBanner = `
   __  ___      __                  
  /  |/  /_ __ / /_  ___ ____  
 / /|_/ / // // _  \\/ _ \`/ _ \\ 
/_/  /_/\\_,_//_//_/\\_,_/_//_/ 
      M U H A N   M U D   C L I E N T
`

const ANSI_COLORS = {
  '0': 'color: inherit; font-weight: normal; background-color: transparent;',
  '1': 'font-weight: bold;',
  '30': 'color: #1e1e24;',
  '31': 'color: #ff6b6b;',
  '32': 'color: #51cf66;',
  '33': 'color: #fcc419;',
  '34': 'color: #339af0;',
  '35': 'color: #cc5de8;',
  '36': 'color: #22b8cf;',
  '37': 'color: #f1f3f5;',
  '90': 'color: #868e96;',
  '91': 'color: #ff8787;',
  '92': 'color: #69db7c;',
  '93': 'color: #ffd43b;',
  '94': 'color: #4dabf7;',
  '95': 'color: #da77f2;',
  '96': 'color: #3bc9db;',
  '97': 'color: #ffffff;',
}

const ANSI_REGEX = /\u001b\[([0-9;]*)m/g

// Parse ANSI escape codes to HTML once per log entry (no unclosed <span> leaks)
const ansiToHtml = (text) => {
  let html = text
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')

  let openSpans = 0
  html = html.replace(ANSI_REGEX, (_match, p1) => {
    if (!p1 || p1 === '0') {
      let result = ''
      while (openSpans > 0) {
        result += '</span>'
        openSpans--
      }
      return result
    }

    let styles = ''
    const codes = p1.split(';')
    for (let i = 0; i < codes.length; i++) {
      const style = ANSI_COLORS[codes[i]]
      if (style) styles += style
    }

    if (!styles) return ''
    openSpans++
    return `<span style="${styles}">`
  })

  while (openSpans > 0) {
    html += '</span>'
    openSpans--
  }

  return html
}

// Coalesced auto scroll (instant snap avoids CSS smooth-scroll lag on burst updates)
const scrollToBottom = () => {
  if (scrollRafId !== null) return
  scrollRafId = requestAnimationFrame(() => {
    scrollRafId = null
    if (terminalBody.value) {
      terminalBody.value.scrollTo({ top: terminalBody.value.scrollHeight, behavior: 'instant' })
    }
  })
}

// Flush queued logs in a single atomic shallowRef update per animation frame.
// ANSI-to-HTML conversion is deferred here so off-frame burst messages pay zero regex/DOM cost.
const flushLogs = () => {
  flushRafId = null
  if (pendingLogs.length === 0) return

  const activeMaxLogs = autoRunning.value && autoSpeed.value === 'turbo' ? 120 : MAX_LOGS
  const rawBatch =
    pendingLogs.length > activeMaxLogs
      ? pendingLogs.slice(pendingLogs.length - activeMaxLogs)
      : pendingLogs
  pendingLogs = []

  const formattedBatch = new Array(rawBatch.length)
  for (let i = 0; i < rawBatch.length; i++) {
    const item = rawBatch[i]
    formattedBatch[i] = item.isInput
      ? { id: item.id, text: item.raw, html: '', isInput: true }
      : { id: item.id, text: '', html: ansiToHtml(item.raw), isInput: false }
  }

  if (formattedBatch.length >= activeMaxLogs) {
    logs.value = formattedBatch
  } else {
    const combined = logs.value.concat(formattedBatch)
    logs.value =
      combined.length > activeMaxLogs ? combined.slice(combined.length - activeMaxLogs) : combined
  }
  scrollToBottom()
}

// Queue logs with amortized O(1) trimming (parsed to HTML only for rendered frames)
const addLog = (message, isInput = false) => {
  pendingLogs.push({
    id: nextLogId++,
    raw: isInput ? `\n> ${message}` : message,
    isInput,
  })

  if (pendingLogs.length >= MAX_LOGS * 2) {
    pendingLogs = pendingLogs.slice(pendingLogs.length - MAX_LOGS)
  }

  if (flushRafId === null) {
    flushRafId = requestAnimationFrame(flushLogs)
  }
}

const syncAutoHud = () => {
  autoHudRafId = null
  autoCompleted.value = autoCompletedRaw
  autoUnknown.value = autoUnknownRaw
  autoAmbiguous.value = autoAmbiguousRaw
  autoCurrentCmd.value = autoCurrentCmdRaw
  if (autoStartedAt > 0) {
    const elapsed = Math.max(0.001, (performance.now() - autoStartedAt) / 1000)
    autoElapsedSec.value = Number(elapsed.toFixed(1))
    autoCmdPerSec.value = Math.round(autoCompletedRaw / elapsed)
  }
}

const scheduleAutoHud = () => {
  if (autoHudRafId !== null) return
  autoHudRafId = requestAnimationFrame(syncAutoHud)
}

const clearAutoTimers = () => {
  if (autoStepTimer !== null) {
    clearTimeout(autoStepTimer)
    autoStepTimer = null
  }
  if (autoHudRafId !== null) {
    cancelAnimationFrame(autoHudRafId)
    autoHudRafId = null
  }
}

const stopAutoPlay = (reason = '') => {
  clearAutoTimers()
  autoRunning.value = false
  autoPaused.value = false
  autoInFlightReplies = 0
  autoFinalStatusPending = false
  syncAutoHud()
  if (reason) {
    addLog(`\n\u001b[93m${reason}\u001b[0m\n`)
  }
}

const finishAutoPlay = () => {
  const elapsed = Math.max(0.001, (performance.now() - autoStartedAt) / 1000)
  const rate = Math.round(autoCompletedRaw / elapsed)
  const summary = `[자동 플레이 완료] ${autoCompletedRaw.toLocaleString()}회 수행 (${elapsed.toFixed(2)}초, 평균 ${rate.toLocaleString()} cmd/s, 오인식 ${autoUnknownRaw}건, 모호성 ${autoAmbiguousRaw}건)`
  autoDoneSummary.value = summary
  clearAutoTimers()
  autoRunning.value = false
  autoPaused.value = false
  autoInFlightReplies = 0
  autoFinalStatusPending = false
  syncAutoHud()
  addLog(`\n\u001b[92m${summary}\u001b[0m\n`)
}

const dispatchNextAutoStep = () => {
  if (!autoRunning.value || autoPaused.value || !socket || !isConnected.value) return

  const mode = SPEED_MODES[autoSpeed.value] ?? SPEED_MODES.watch
  const batch = collectAutoPlayBatch(
    {
      phase: promptPhase,
      currentRoom,
      cycleIndex: autoCycleIndex,
      completedCount: autoCompletedRaw,
      targetCount: autoTarget.value,
    },
    mode.batchSize
  )

  if (batch.steps.length === 0) {
    if (promptPhase === 'board_title' || promptPhase === 'board_body') {
      autoInFlightReplies = 1
      sendCommand('!!', { recordHistory: false })
      return
    }
    if (!autoFinalStatusPending) {
      autoFinalStatusPending = true
      autoInFlightReplies = 1
      autoCurrentCmdRaw = '상태'
      sendCommand('상태', { recordHistory: false })
      scheduleAutoHud()
    }
    return
  }

  autoCycleIndex = batch.nextCycleIndex
  autoCompletedRaw += batch.completedDelta
  const lastStep = batch.steps[batch.steps.length - 1]
  autoCurrentCmdRaw = lastStep.cmd || '[엔터]'
  autoInFlightReplies = batch.expectedReplies

  if (batch.steps.length === 1) {
    sendCommand(batch.steps[0].cmd, { recordHistory: false, allowEmpty: true })
  } else {
    const wireLines = new Array(batch.steps.length)
    for (let i = 0; i < batch.steps.length; i++) {
      const cmd = batch.steps[i].cmd
      wireLines[i] = cmd
      if (cmd.trim()) {
        addLog(cmd, true)
      }
    }
    socket.send(wireLines.join('\n') + '\n')
  }
  scheduleAutoHud()

  if (autoInFlightReplies === 0) {
    scheduleNextAutoStep()
  }
}

const scheduleNextAutoStep = () => {
  if (!autoRunning.value || autoPaused.value) return
  const delay = SPEED_MODES[autoSpeed.value]?.delayMs ?? 0
  if (delay === 0) {
    dispatchNextAutoStep()
  } else {
    if (autoStepTimer !== null) clearTimeout(autoStepTimer)
    autoStepTimer = setTimeout(() => {
      autoStepTimer = null
      dispatchNextAutoStep()
    }, delay)
  }
}

const startAutoPlay = () => {
  if (!isConnected.value || !socket) {
    addLog('\n[오류] 서버에 연결된 상태에서 자동 플레이를 시작할 수 있습니다.\n')
    return
  }
  clearAutoTimers()
  autoCycleIndex = 0
  autoCompletedRaw = 0
  autoUnknownRaw = 0
  autoAmbiguousRaw = 0
  autoCurrentCmdRaw = ''
  autoDoneSummary.value = ''
  autoElapsedSec.value = 0
  autoCmdPerSec.value = 0
  autoStartedAt = performance.now()
  autoInFlightReplies = 0
  autoFinalStatusPending = false
  autoRunning.value = true
  autoPaused.value = false
  syncAutoHud()
  addLog(
    `\n\u001b[96m[자동 플레이 시작] 목표 ${autoTarget.value.toLocaleString()}회 (${SPEED_MODES[autoSpeed.value].label}) — 실제 플레이어 명령어를 라이브로 실행합니다.\u001b[0m\n`
  )
  dispatchNextAutoStep()
}

const togglePauseAutoPlay = () => {
  if (!autoRunning.value) return
  autoPaused.value = !autoPaused.value
  if (autoPaused.value) {
    if (autoStepTimer !== null) {
      clearTimeout(autoStepTimer)
      autoStepTimer = null
    }
  } else if (autoInFlightReplies === 0) {
    scheduleNextAutoStep()
  }
}

const setAutoSpeed = (speedId) => {
  autoSpeed.value = speedId
  if (autoRunning.value && !autoPaused.value && autoInFlightReplies === 0) {
    if (autoStepTimer !== null) {
      clearTimeout(autoStepTimer)
      autoStepTimer = null
    }
    scheduleNextAutoStep()
  }
}

// Safely tear down existing socket without firing stale handlers
const cleanupSocket = () => {
  if (!socket) return
  const old = socket
  socket = null
  old.onopen = null
  old.onmessage = null
  old.onclose = null
  old.onerror = null
  if (old.readyState === WebSocket.OPEN || old.readyState === WebSocket.CONNECTING) {
    old.close()
  }
}

// Initialize connection
const connect = () => {
  if (autoRunning.value) {
    stopAutoPlay('[자동 플레이] 서버 재연결로 중지되었습니다.')
  }
  cleanupSocket()

  isConnecting.value = true
  isConnected.value = false
  promptPhase = 'unknown'
  currentRoom = null
  addLog('\n서버에 연결을 시도하는 중입니다...')

  try {
    const ws = new WebSocket(serverUrl.value)
    socket = ws

    ws.onopen = () => {
      if (socket !== ws) return
      isConnected.value = true
      isConnecting.value = false
      addLog('\n서버에 성공적으로 연결되었습니다.\n')
    }

    ws.onmessage = (event) => {
      if (socket !== ws) return
      const payload = typeof event.data === 'string' ? event.data : String(event.data)
      promptPhase = detectPromptPhase(payload, promptPhase)
      currentRoom = detectRoomName(payload, currentRoom)

      if (autoRunning.value) {
        if (payload.includes('무슨 말인지 모르겠습니다')) autoUnknownRaw++
        if (payload.includes('명령어가 모호합니다')) autoAmbiguousRaw++
      }

      addLog(payload)

      if (autoRunning.value && autoInFlightReplies > 0) {
        autoInFlightReplies--
        if (autoInFlightReplies === 0) {
          if (autoFinalStatusPending) {
            finishAutoPlay()
          } else if (!autoPaused.value) {
            scheduleNextAutoStep()
          }
        }
      }
    }

    ws.onclose = () => {
      if (socket !== ws) return
      isConnected.value = false
      isConnecting.value = false
      if (autoRunning.value) {
        stopAutoPlay('[자동 플레이] 서버 연결이 끊어져 중지되었습니다.')
      }
      addLog('\n서버와의 연결이 끊어졌습니다.\n')
    }

    ws.onerror = (error) => {
      if (socket !== ws) return
      isConnecting.value = false
      if (autoRunning.value) {
        stopAutoPlay('[자동 플레이] 연결 오류로 중지되었습니다.')
      }
      addLog(`\n오류가 발생했습니다: ${error.message || '서버에 연결할 수 없습니다.'}\n`)
    }
  } catch (e) {
    isConnecting.value = false
    addLog(`\n연결 예외 발생: ${e.message}\n`)
  }
}

// Send command
const sendCommand = (cmdText, options = {}) => {
  const { recordHistory = true, allowEmpty = false } = options
  const isManualEnter = cmdText === undefined
  const text = isManualEnter ? commandInput.value : cmdText

  if (!isManualEnter && !allowEmpty && !text.trim()) return

  if (isManualEnter) {
    commandInput.value = ''
  }

  if (recordHistory && text.trim()) {
    // Push to bounded history without consecutive duplicates
    if (commandHistory.value[commandHistory.value.length - 1] !== text) {
      commandHistory.value.push(text)
      if (commandHistory.value.length > MAX_HISTORY) {
        commandHistory.value.splice(0, commandHistory.value.length - MAX_HISTORY)
      }
    }
    historyIndex.value = commandHistory.value.length
  }

  if (socket && isConnected.value) {
    if (text.trim()) {
      addLog(text, true)
    }
    socket.send(text + '\n')
  } else if (text.trim()) {
    addLog(text, true)
    addLog('\n[오류] 서버에 연결되어 있지 않아 명령어를 보낼 수 없습니다.\n')
  }
}

// Guard against Korean/CJK IME double-submit or partial-syllable submit on Enter
const handleEnter = (event) => {
  if (event.isComposing || event.keyCode === 229) return
  event.preventDefault()
  sendCommand()
}

// History cycling (Arrow Keys)
const cycleHistory = (direction) => {
  if (commandHistory.value.length === 0) return

  if (direction === 'up') {
    if (historyIndex.value > 0) {
      historyIndex.value--
      commandInput.value = commandHistory.value[historyIndex.value]
    }
  } else if (direction === 'down') {
    if (historyIndex.value < commandHistory.value.length - 1) {
      historyIndex.value++
      commandInput.value = commandHistory.value[historyIndex.value]
    } else {
      historyIndex.value = commandHistory.value.length
      commandInput.value = ''
    }
  }
}

// Quick command buttons helper
const quickCmd = (cmd) => {
  sendCommand(cmd)
}

// Clear screen
const clearScreen = () => {
  pendingLogs = []
  if (flushRafId !== null) {
    cancelAnimationFrame(flushRafId)
    flushRafId = null
  }
  logs.value = []
}

// Set WebSocket host automatically on mount
onMounted(() => {
  const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
  serverUrl.value = `${protocol}//${window.location.host}/ws`
  connect()
})

onBeforeUnmount(() => {
  clearAutoTimers()
  if (flushRafId !== null) {
    cancelAnimationFrame(flushRafId)
    flushRafId = null
  }
  if (scrollRafId !== null) {
    cancelAnimationFrame(scrollRafId)
    scrollRafId = null
  }
  pendingLogs = []
  cleanupSocket()
})
</script>

<template>
  <div :class="{ 'scanlines': useScanlines }"></div>

  <!-- Header -->
  <header class="app-header">
    <div class="logo-container">
      <div class="logo-text">MUHAN MUD</div>
      <div class="logo-badge">Go Port</div>
    </div>

    <div style="display: flex; gap: 12px; align-items: center;">
      <!-- Connection Badge -->
      <div 
        class="status-badge" 
        :class="{ 
          'connected': isConnected, 
          'connecting': isConnecting, 
          'disconnected': !isConnected && !isConnecting 
        }"
      >
        <span class="status-dot"></span>
        <span>
          {{ isConnected ? '연결 완료' : isConnecting ? '연결 중...' : '연결 끊김' }}
        </span>
      </div>

      <!-- Settings Button -->
      <button class="console-btn" @click="showSettings = true" title="설정" aria-label="설정">
        <svg xmlns="http://www.w3.org/2000/svg" width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
          <circle cx="12" cy="12" r="3"></circle>
          <path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 0 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 0 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 0 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 0 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z"></path>
        </svg>
      </button>
    </div>
  </header>

  <!-- Main Grid -->
  <main class="main-layout">
    <!-- Left Column: Terminal -->
    <section class="terminal-panel glass-panel">
      <!-- Terminal Window Header -->
      <div class="terminal-header">
        <div class="terminal-title">
          <span>&gt;_ CONSOLE</span>
        </div>
        <div class="console-actions">
          <button class="console-btn" @click="clearScreen" title="화면 지우기" aria-label="화면 지우기">
            <svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
              <path d="M3 6h18M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6m3 0V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2"></path>
            </svg>
          </button>
        </div>
      </div>

      <!-- Console Body -->
      <div class="terminal-body" ref="terminalBody">
        <!-- ASCII Welcome Art -->
        <pre class="ascii-welcome">{{ asciiBanner }}</pre>

        <!-- Log List -->
        <template v-for="log in logs" :key="log.id">
          <div v-if="log.isInput" style="color: var(--color-primary); font-weight: bold;">
            {{ log.text }}
          </div>
          <div v-else v-html="log.html"></div>
        </template>
      </div>

      <!-- Command Input -->
      <div class="terminal-input-container">
        <div class="input-prompt">&gt;</div>
        <input 
          type="text" 
          class="terminal-input" 
          :value="commandInput"
          @input="commandInput = $event.target.value"
          @compositionend="commandInput = $event.target.value"
          @keydown.enter="handleEnter"
          @keydown.up.prevent="cycleHistory('up')"
          @keydown.down.prevent="cycleHistory('down')"
          placeholder="명령어를 입력하세요..." 
          aria-label="명령어 입력"
          autofocus
        />
      </div>
    </section>

    <!-- Right Column: Sidebar controls -->
    <aside class="sidebar-panel glass-panel">
      <div class="sidebar-content">
        <!-- Live Auto-Play Test Runner -->
        <div class="sidebar-section">
          <div class="section-title">라이브 자동 플레이</div>

          <div class="autoplay-preset-grid" role="group" aria-label="자동 플레이 목표 횟수">
            <button
              v-for="cnt in PRESET_COUNTS"
              :key="cnt"
              class="action-btn autoplay-chip"
              :class="{ active: autoTarget === cnt }"
              :disabled="autoRunning"
              @click="autoTarget = cnt"
            >
              {{ cnt.toLocaleString() }}회
            </button>
          </div>

          <div class="autoplay-preset-grid" role="group" aria-label="자동 플레이 속도">
            <button
              v-for="mode in SPEED_LIST"
              :key="mode.id"
              class="action-btn autoplay-chip"
              :class="{ active: autoSpeed === mode.id }"
              @click="setAutoSpeed(mode.id)"
            >
              {{ mode.label }}
            </button>
          </div>

          <button
            v-if="!autoRunning"
            class="btn-primary autoplay-start-btn"
            :disabled="!isConnected"
            @click="startAutoPlay"
          >
            ▶ {{ autoTarget.toLocaleString() }}회 자동 플레이 시작
          </button>
          <div v-else class="action-grid">
            <button class="action-btn" @click="togglePauseAutoPlay">
              {{ autoPaused ? '재개' : '일시정지' }}
            </button>
            <button
              class="action-btn"
              style="border-color: rgba(231, 76, 60, 0.35); color: var(--color-danger);"
              @click="stopAutoPlay('[자동 플레이] 사용자가 중지했습니다.')"
            >
              중지
            </button>
          </div>

          <div v-if="autoRunning || autoCompleted > 0" class="autoplay-progress-card">
            <div class="autoplay-progress-row">
              <span>{{ autoCompleted.toLocaleString() }} / {{ autoTarget.toLocaleString() }}</span>
              <span>{{ autoPercent }}% · {{ autoCmdPerSec.toLocaleString() }} cmd/s</span>
            </div>
            <div class="autoplay-bar-track">
              <div class="autoplay-bar-fill" :style="{ width: autoPercent + '%' }"></div>
            </div>
            <div class="autoplay-meta-row">
              <span class="autoplay-cmd-now">&gt; {{ autoCurrentCmd || '-' }}</span>
              <span>오류 {{ autoUnknown + autoAmbiguous }}건</span>
            </div>
          </div>
        </div>

        <!-- Quick Action Keypad -->
        <div class="sidebar-section">
          <div class="section-title">방향 이동 키패드</div>
          <div class="keypad-grid">
            <button class="keypad-btn" @click="quickCmd('위')">위</button>
            <button class="keypad-btn" @click="quickCmd('북')">북</button>
            <button class="keypad-btn empty"></button>
            
            <button class="keypad-btn" @click="quickCmd('서')">서</button>
            <button class="keypad-btn" @click="quickCmd('봐')">봐</button>
            <button class="keypad-btn" @click="quickCmd('동')">동</button>
            
            <button class="keypad-btn" @click="quickCmd('밑')">밑</button>
            <button class="keypad-btn" @click="quickCmd('남')">남</button>
            <button class="keypad-btn empty"></button>
          </div>
        </div>

        <!-- Quick Action Command Buttons -->
        <div class="sidebar-section">
          <div class="section-title">빠른 명령어</div>
          <div class="action-grid">
            <button class="action-btn" @click="quickCmd('상태')">상태</button>
            <button class="action-btn" @click="quickCmd('인벤')">인벤토리</button>
            <button class="action-btn" @click="quickCmd('도망')">도망</button>
            <button class="action-btn" @click="quickCmd('저장')">게임 저장</button>
            <button class="action-btn" @click="quickCmd('목매달기')" style="border-color: rgba(231, 76, 60, 0.3); color: var(--color-danger);">자살신청</button>
            <button class="action-btn" @click="quickCmd('접속자')">접속자</button>
          </div>
        </div>

        <!-- Info Card -->
        <div class="sidebar-section">
          <div class="section-title">게임 인포메이션</div>
          <div class="game-stats-grid">
            <div class="stat-card">
              <div class="stat-val">인제로</div>
              <div class="stat-lbl">Default Character</div>
            </div>
            <div class="stat-card">
              <div class="stat-val">127.0.0.1</div>
              <div class="stat-lbl">Server IP</div>
            </div>
          </div>
        </div>

        <!-- Extra Display Toggle Settings -->
        <div class="sidebar-section">
          <div class="section-title">디스플레이 필터</div>
          <div style="display: flex; align-items: center; justify-content: space-between; font-size: 13px;">
            <span>CRT 스캔라인 효과</span>
            <input type="checkbox" v-model="useScanlines" style="cursor: pointer;" />
          </div>
        </div>
      </div>
    </aside>
  </main>

  <!-- Settings Modal Overlay -->
  <div class="settings-overlay" v-if="showSettings">
    <div class="settings-modal glass-panel">
      <div class="modal-header">
        <div class="modal-title">웹소켓 서버 설정</div>
        <button class="console-btn" @click="showSettings = false" aria-label="설정 닫기">
          <svg xmlns="http://www.w3.org/2000/svg" width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
            <line x1="18" y1="6" x2="6" y2="18"></line>
            <line x1="6" y1="6" x2="18" y2="18"></line>
          </svg>
        </button>
      </div>
      <div class="form-group">
        <label for="ws-url">웹소켓 서버 주소</label>
        <input 
          type="text" 
          id="ws-url" 
          class="form-control" 
          v-model="serverUrl" 
          placeholder="ws://localhost:4041"
          @keyup.enter="connect(); showSettings = false"
        />
      </div>
      <button class="btn-primary" @click="connect(); showSettings = false" style="width: 100%;">
        서버 재연결
      </button>
    </div>
  </div>
</template>
