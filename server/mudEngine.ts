import { DIRECTION_ALIASES, resolveCommand } from './commandResolver.ts';

export interface Item {
  id: string;
  name: string;
  description: string;
  kind: 'weapon' | 'armor' | 'potion' | 'container' | 'misc';
  attack?: number;
  defense?: number;
  healHp?: number;
  healMp?: number;
  value: number;
  contents?: string[];
}

export interface Npc {
  id: string;
  name: string;
  description: string;
  dialogue: string[];
}

export interface Monster {
  id: string;
  name: string;
  description: string;
  level: number;
  hp: number;
  maxHp: number;
  attack: number;
  xp: number;
  gold: number;
}

export interface Room {
  id: string;
  name: string;
  ascii?: string;
  description: string;
  exits: Record<string, string>;
  npcs: Npc[];
  monsters: Monster[];
  items: Item[];
}

export interface BoardPost {
  id: number;
  author: string;
  date: string;
  views: number;
  title: string;
  body: string;
}

export interface PlayerRecord {
  name: string;
  password: string;
  gender: '남자' | '여자';
  className: string;
  raceName: string;
  alignment: '선함' | '악함';
  weaponProf: string;
  level: number;
  xp: number;
  hp: number;
  maxHp: number;
  mp: number;
  maxMp: number;
  gold: number;
  stats: {
    str: number;
    dex: number;
    con: number;
    int: number;
    pie: number;
  };
  roomId: string;
  inventory: Item[];
  equippedWeapon: Item | null;
  equippedArmor: Item | null;
}

export interface SessionSink {
  send: (text: string) => void;
  close: () => void;
}

type LoginStep =
  | 'name'
  | 'password'
  | 'create_confirm'
  | 'create_enter'
  | 'create_gender'
  | 'create_class'
  | 'create_stats'
  | 'create_weapon'
  | 'create_alignment'
  | 'create_race'
  | 'create_password'
  | 'news_wait'
  | 'playing'
  | 'board_title'
  | 'board_body'
  | 'suicide_confirm';

interface CreateDraft {
  name: string;
  gender: '남자' | '여자';
  className: string;
  stats: { str: number; dex: number; con: number; int: number; pie: number };
  weaponProf: string;
  alignment: '선함' | '악함';
  raceName: string;
}

interface SessionState {
  id: string;
  sink: SessionSink;
  step: LoginStep;
  playerName: string | null;
  passwordFailures: number;
  draft: Partial<CreateDraft>;
  boardDraftTitle: string;
  boardDraftLines: string[];
}

const ANSI = {
  reset: '\u001b[0m',
  bold: '\u001b[1m',
  red: '\u001b[31m',
  green: '\u001b[32m',
  yellow: '\u001b[33m',
  blue: '\u001b[34m',
  magenta: '\u001b[35m',
  cyan: '\u001b[36m',
  white: '\u001b[37m',
  gray: '\u001b[90m',
  brightRed: '\u001b[91m',
  brightGreen: '\u001b[92m',
  brightYellow: '\u001b[93m',
  brightCyan: '\u001b[96m',
};

const CLASSES = [
  '자객',
  '권법가',
  '불제자',
  '검사',
  '도술사',
  '무사',
  '포졸',
  '도둑',
] as const;

const WEAPONS = ['도', '검', '봉', '창', '궁'] as const;

const RACES = [
  '난장이족',
  '용신족',
  '땅귀신족',
  '요괴족',
  '거인족',
  '토신족',
  '인간족',
  '도깨비족',
] as const;

const MAX_LINE_LENGTH = 512;
const MAX_BOARD_POSTS = 100;
const MAX_BOARD_DISPLAY = 20;
const MAX_BOARD_DRAFT_LINES = 50;
const MAX_BOARD_LINE_LEN = 200;
const MAX_BOARD_TITLE_LEN = 80;
const MAX_PLAYERS = 500;
const MAX_INVENTORY_ITEMS = 50;
const MAX_ROOM_ITEMS = 50;
const MAX_LEVEL = 127;
const MAX_GOLD = 999_999_999;

const KST_TIME_FORMATTER = new Intl.DateTimeFormat('ko-KR', {
  timeZone: 'Asia/Seoul',
  year: 'numeric',
  month: 'numeric',
  day: 'numeric',
  hour: 'numeric',
  minute: '2-digit',
  second: '2-digit',
});
const GOLD_FORMATTER = new Intl.NumberFormat('en-US');

const ROOM_POTION_RESPAWNS: Readonly<Record<string, () => Item>> = {
  'room:00003': () => ({
    id: 'item:potion-east',
    name: '초보자 포션',
    description: '마시면 체력을 30 회복시켜 주는 붉은 물약입니다.',
    kind: 'potion',
    healHp: 30,
    value: 50,
  }),
  'room:00005': () => ({
    id: 'item:mana-herb',
    name: '푸른 약초',
    description: '마시거나 복용하면 도력을 25 회복해 주는 약초입니다.',
    kind: 'potion',
    healMp: 25,
    value: 60,
  }),
};

function findBestItemIndex(items: Item[], target: string): number {
  const exact = items.findIndex((i) => i.name === target);
  if (exact !== -1) return exact;
  const prefix = items.findIndex((i) => i.name.startsWith(target));
  if (prefix !== -1) return prefix;
  return items.findIndex((i) => i.name.includes(target));
}

function isInGameStep(step: LoginStep): boolean {
  return (
    step === 'playing' ||
    step === 'board_title' ||
    step === 'board_body' ||
    step === 'suicide_confirm'
  );
}

function createInitialRooms(): Map<string, Room> {
  const rooms: Room[] = [
    {
      id: 'room:00001',
      name: '통계 무한 광장',
      ascii: [
        '         . . . .  (생명의 나무)  . . . .',
        '              \\    \\ | /    /',
        '               `--.[|||].--\'',
        '                    |||',
        '               ____/|||\\____',
      ].join('\n'),
      description:
        '무한대전의 중심인 통계 무한 광장입니다. 하늘 높이 뻗은 거대한 생명의 나무가 은은한 푸른빛을 내며 모험가들을 맞이합니다. 한쪽에는 나무로 만든 게시판과 사물함이 놓여 있습니다.',
      exits: {
        북: 'room:00002',
        동: 'room:00003',
        남: 'room:00004',
        서: 'room:00005',
        밑: 'room:00006',
        백화점: 'room:00007',
        무한청사: 'room:00008',
        지존관: 'room:00009',
      },
      npcs: [
        {
          id: 'npc:gyeseok',
          name: '계석치무',
          description: '생명의 나무를 지키는 현자인 계석치무가 명상에 잠겨 있습니다.',
          dialogue: [
            '계석치무가 부드럽게 말합니다: "무한 세계에 오신 것을 환영하네. 동쪽 수련장에서 몸을 풀고, 다치면 언제든 광장으로 돌아와 휴식하게."',
            '계석치무가 덧붙입니다: "도움이 필요하면 \'도움말\'이나 \'환영\'을 입력해 보게나."',
          ],
        },
        {
          id: 'npc:guide',
          name: '늙은 안내원',
          description: '오래된 지도를 품에 안은 늙은 안내원이 초보자들을 지켜보고 있습니다.',
          dialogue: [
            '늙은 안내원이 웃으며 말합니다: "북쪽은 번화가, 동쪽은 초보자 수련장, 남쪽은 시장, 서쪽은 약초원이라네. 지하로 내려가면 던전이 나오니 조심하게!"',
          ],
        },
      ],
      monsters: [],
      items: [
        {
          id: 'item:locker',
          name: '사물함',
          description: '물건을 몇 개 보관할 수 있는 낡은 사물함입니다.',
          kind: 'container',
          value: 0,
          contents: ['여포의 단도 (x2)'],
        },
        {
          id: 'item:board',
          name: '게시판',
          description: "나무로 만들어진 광장 게시판입니다. '게시판'으로 글 목록을 볼 수 있습니다.",
          kind: 'misc',
          value: 0,
        },
      ],
    },
    {
      id: 'room:00002',
      name: '무한 북쪽 거리',
      description:
        '화려한 등불이 늘어선 북쪽 대로입니다. 행인들과 무사들이 바쁘게 오가며 무용담을 나누고 있습니다.',
      exits: {
        남: 'room:00001',
        동: 'room:00003',
        서: 'room:00005',
      },
      npcs: [
        {
          id: 'npc:blacksmith',
          name: '대장장이',
          description: '뜨거운 화로 앞에서 쇠를 두드리는 근육질의 대장장이입니다.',
          dialogue: [
            '대장장이가 망치를 멈추고 말합니다: "좋은 무기를 얻으면 \'목검 입어\'처럼 장착해야 제 힘을 발휘한다네!"',
          ],
        },
      ],
      monsters: [],
      items: [
        {
          id: 'item:wooden-sword',
          name: '목검',
          description: '수련용으로 단단하게 깎아 만든 목검입니다.',
          kind: 'weapon',
          attack: 6,
          value: 150,
        },
      ],
    },
    {
      id: 'room:00003',
      name: '동쪽 수련장',
      description:
        '흙먼지가 날리는 넓은 수련장입니다. 초보 모험가들이 실전 감각을 익히기 좋은 곳으로, 야생 몬스터들이 배회하고 있습니다.',
      exits: {
        서: 'room:00001',
        북: 'room:00002',
      },
      npcs: [],
      monsters: [
        {
          id: 'mon:wild-dog',
          name: '들개',
          description: '날카로운 이빨을 드러내며 으르렁거리는 들개입니다.',
          level: 1,
          hp: 24,
          maxHp: 24,
          attack: 4,
          xp: 35,
          gold: 40,
        },
        {
          id: 'mon:bandit',
          name: '산적',
          description: '낡은 칼을 들고 수련장 외곽을 어슬렁거리는 산적입니다.',
          level: 2,
          hp: 40,
          maxHp: 40,
          attack: 7,
          xp: 65,
          gold: 85,
        },
      ],
      items: [
        {
          id: 'item:potion-east',
          name: '초보자 포션',
          description: '마시면 체력을 30 회복시켜 주는 붉은 물약입니다.',
          kind: 'potion',
          healHp: 30,
          value: 50,
        },
      ],
    },
    {
      id: 'room:00004',
      name: '무한 남쪽 시장',
      description:
        '각종 약초와 무구, 음식 냄새가 어우러진 활기찬 시장입니다. 상인들의 흥정 소리가 끊이지 않습니다.',
      exits: {
        북: 'room:00001',
        백화점: 'room:00007',
      },
      npcs: [
        {
          id: 'npc:innkeeper',
          name: '주모',
          description: '넉넉한 인상의 주모가 따끈한 국밥을 퍼주고 있습니다.',
          dialogue: [
            '주모가 환하게 웃으며 말합니다: "고생 많았수! 여기서 \'휴식\'이라고 입력하면 기운을 차릴 수 있을 거요."',
          ],
        },
      ],
      monsters: [],
      items: [
        {
          id: 'item:leather-armor',
          name: '가죽 갑옷',
          description: '질긴 가죽으로 엮어 만든 가벼운 방어구입니다.',
          kind: 'armor',
          defense: 4,
          value: 200,
        },
      ],
    },
    {
      id: 'room:00005',
      name: '서쪽 약초원',
      description:
        '신비로운 향기가 감도는 고요한 약초원입니다. 푸른 이슬을 머금은 약초들이 바람에 흔들립니다.',
      exits: {
        동: 'room:00001',
        북: 'room:00002',
      },
      npcs: [],
      monsters: [],
      items: [
        {
          id: 'item:mana-herb',
          name: '푸른 약초',
          description: '마시거나 복용하면 도력을 25 회복해 주는 약초입니다.',
          kind: 'potion',
          healMp: 25,
          value: 60,
        },
      ],
    },
    {
      id: 'room:00006',
      name: '지하 던전 입구',
      description:
        '습하고 서늘한 기운이 감도는 지하 석실입니다. 어두운 통로 끝에서 뼈 부딪히는 소리가 들려옵니다.',
      exits: {
        위: 'room:00001',
      },
      npcs: [],
      monsters: [
        {
          id: 'mon:skeleton',
          name: '해골 전사',
          description: '녹슨 검을 쥔 해골 전사가 붉은 안광을 번뜩이고 있습니다.',
          level: 3,
          hp: 55,
          maxHp: 55,
          attack: 9,
          xp: 110,
          gold: 150,
        },
      ],
      items: [],
    },
    {
      id: 'room:00007',
      name: '무한 백화점',
      description:
        '고급 무구와 희귀 물품이 진열된 대형 상점입니다. 벽면에는 무한 상단의 문양이 걸려 있습니다.',
      exits: {
        나가는길: 'room:00001',
        남: 'room:00004',
      },
      npcs: [],
      monsters: [],
      items: [
        {
          id: 'item:steel-blade',
          name: '강철 검',
          description: '날이 잘 선 강철 검입니다.',
          kind: 'weapon',
          attack: 12,
          value: 500,
        },
      ],
    },
    {
      id: 'room:00008',
      name: '무한청사',
      description:
        '무한 대륙의 행정과 모험가 등록을 담당하는 웅장한 석조 건물입니다.',
      exits: {
        나가는길: 'room:00001',
        남: 'room:00001',
      },
      npcs: [],
      monsters: [],
      items: [],
    },
    {
      id: 'room:00009',
      name: '지존관',
      description:
        '전설적인 고수들의 이름이 황금 석판에 새겨진 명예의 전당입니다.',
      exits: {
        나가는길: 'room:00001',
        서: 'room:00001',
      },
      npcs: [],
      monsters: [],
      items: [],
    },
  ];

  return new Map(rooms.map((room) => [room.id, room]));
}

function createDefaultPlayer(): PlayerRecord {
  return {
    name: '인제로',
    password: '1234',
    gender: '남자',
    className: '검사',
    raceName: '인간족',
    alignment: '선함',
    weaponProf: '검',
    level: 1,
    xp: 0,
    hp: 56,
    maxHp: 56,
    mp: 50,
    maxMp: 50,
    gold: 1000,
    stats: { str: 12, dex: 10, con: 12, int: 10, pie: 10 },
    roomId: 'room:00001',
    inventory: [
      {
        id: 'item:starter-sword',
        name: '수련용 목검',
        description: '초보 검사가 사용하는 기본 목검입니다.',
        kind: 'weapon',
        attack: 5,
        value: 100,
      },
      {
        id: 'item:starter-potion',
        name: '초보자 포션',
        description: '마시면 체력을 30 회복시켜 주는 붉은 물약입니다.',
        kind: 'potion',
        healHp: 30,
        value: 50,
      },
    ],
    equippedWeapon: null,
    equippedArmor: null,
  };
}

function createInitialPosts(): BoardPost[] {
  return [
    {
      id: 142,
      author: '유리',
      date: '01/03',
      views: 8,
      title: '[공지] 무한대전 웹 터미널 접속 안내',
      body: '무한대전에 오신 것을 환영합니다!\n방향 키패드나 명령어 입력으로 자유롭게 탐험해 보세요.\n기본 체험 계정: 인제로 / 암호: 1234',
    },
    {
      id: 143,
      author: '계석치무',
      date: '01/05',
      views: 14,
      title: '[초보자 팁] 동쪽 수련장 사냥 가이드',
      body: "광장에서 '동'을 입력해 수련장으로 이동한 뒤, '들개 공격'으로 전투를 시작할 수 있습니다.\n체력이 부족하면 '초보자 포션 마셔' 또는 '휴식'을 사용하세요.",
    },
  ];
}

export class MudWorld {
  private readonly rooms: Map<string, Room>;
  private readonly players: Map<string, PlayerRecord>;
  private readonly sessions: Map<string, SessionState>;
  private readonly boardPosts: BoardPost[];
  private boardListCache: string | null = null;
  private nextPostId = 144;
  private nextSessionSeq = 1;

  constructor() {
    this.rooms = createInitialRooms();
    this.players = new Map();
    const defaultPlayer = createDefaultPlayer();
    this.players.set(defaultPlayer.name, defaultPlayer);
    this.sessions = new Map();
    this.boardPosts = createInitialPosts();
  }

  public getStats(): { onlinePlayers: number; rooms: number; registeredPlayers: number; boardPosts: number } {
    let onlinePlayers = 0;
    for (const s of this.sessions.values()) {
      if (isInGameStep(s.step)) {
        onlinePlayers++;
      }
    }
    return {
      onlinePlayers,
      rooms: this.rooms.size,
      registeredPlayers: this.players.size,
      boardPosts: this.boardPosts.length,
    };
  }

  public attachSession(sink: SessionSink): string {
    const id = `s${this.nextSessionSeq++}`;
    const state: SessionState = {
      id,
      sink,
      step: 'name',
      playerName: null,
      passwordFailures: 0,
      draft: {},
      boardDraftTitle: '',
      boardDraftLines: [],
    };
    this.sessions.set(id, state);
    sink.send(
      `${ANSI.brightCyan}무한대전(Muhan MUD) 서버에 오신 것을 환영합니다.${ANSI.reset}\n` +
        `${ANSI.gray}(기본 체험 계정: 인제로 / 암호: 1234, 또는 새 한글 이름으로 캐릭터 생성)${ANSI.reset}\n\n` +
        '당신의 이름은 무엇입니까? '
    );
    return id;
  }

  public detachSession(sessionId: string): void {
    const session = this.sessions.get(sessionId);
    if (!session) return;
    if (session.playerName && isInGameStep(session.step)) {
      const player = this.players.get(session.playerName);
      if (player) {
        this.broadcastToRoom(
          player.roomId,
          `\n${ANSI.gray}${player.name}님이 무한 세계에서 떠났습니다.${ANSI.reset}\n`,
          sessionId
        );
      }
    }
    session.boardDraftTitle = '';
    session.boardDraftLines.length = 0;
    session.draft = {};
    this.sessions.delete(sessionId);
  }

  public handleLine(sessionId: string, rawLine: string): void {
    const session = this.sessions.get(sessionId);
    if (!session) return;
    const stripped = rawLine.replace(/\r?\n$/, '');
    const capped = stripped.length > MAX_LINE_LENGTH ? stripped.slice(0, MAX_LINE_LENGTH) : stripped;
    const sanitized = capped
      .replace(/\u001b\[[0-9;?]*[ -/]*[@-~]/g, '')
      .replace(/[\u0000-\u0008\u000b-\u001f\u007f]/g, '');
    const line = sanitized.normalize('NFC');

    switch (session.step) {
      case 'name':
        this.handleLoginName(session, line);
        return;
      case 'password':
        this.handleLoginPassword(session, line);
        return;
      case 'create_confirm':
        this.handleCreateConfirm(session, line);
        return;
      case 'create_enter':
        session.step = 'create_gender';
        session.sink.send('\n당신은 남자입니까, 여자입니까(남자/여자)? ');
        return;
      case 'create_gender':
        this.handleCreateGender(session, line);
        return;
      case 'create_class':
        this.handleCreateClass(session, line);
        return;
      case 'create_stats':
        this.handleCreateStats(session, line);
        return;
      case 'create_weapon':
        this.handleCreateWeapon(session, line);
        return;
      case 'create_alignment':
        this.handleCreateAlignment(session, line);
        return;
      case 'create_race':
        this.handleCreateRace(session, line);
        return;
      case 'create_password':
        this.handleCreatePassword(session, line);
        return;
      case 'news_wait':
        this.enterGame(session);
        return;
      case 'board_title':
        this.handleBoardTitle(session, line);
        return;
      case 'board_body':
        this.handleBoardBody(session, line);
        return;
      case 'suicide_confirm':
        this.handleSuicideConfirm(session, line);
        return;
      case 'playing':
        this.handleGameCommand(session, line);
        return;
    }
  }

  private handleLoginName(session: SessionState, raw: string): void {
    const name = raw.trim().replace(/^["'`]+|["'`]+$/g, '').trim();
    if (!name) {
      session.sink.send('이름은 한 자 이상이어야 합니다.\n당신의 이름은 무엇입니까? ');
      return;
    }
    const existing = this.players.get(name);
    if (existing) {
      session.playerName = existing.name;
      session.step = 'password';
      session.passwordFailures = 0;
      session.sink.send('암호를 넣어 주십시요: ');
      return;
    }
    if (name.length > 12) {
      session.sink.send('이름이 너무 깁니다.\n\n당신의 이름은 무엇입니까? ');
      return;
    }
    if (!/^[가-힣]+$/.test(name)) {
      session.sink.send('이름은 한글로 적으셔야 합니다.\n\n당신의 이름은 무엇입니까? ');
      return;
    }
    if (['무한', '미지', '미르', '클론'].includes(name)) {
      session.sink.send('사용할 수 없는 이름입니다.\n\n당신의 이름은 무엇입니까? ');
      return;
    }
    session.draft = { name };
    session.step = 'create_confirm';
    session.sink.send(`\n${name}으로 새 캐릭터를 만드시겠습니까(예/아니오)? `);
  }

  private handleLoginPassword(session: SessionState, raw: string): void {
    const player = session.playerName ? this.players.get(session.playerName) : undefined;
    if (!player) {
      session.step = 'name';
      session.sink.send('플레이어 정보를 찾을 수 없습니다.\n당신의 이름은 무엇입니까? ');
      return;
    }
    if (raw === player.password) {
      this.disconnectDuplicateSessions(player.name, session.id);
      session.step = 'news_wait';
      session.sink.send(
        `\n${ANSI.brightGreen}무한에 접속했습니다.${ANSI.reset}\n` +
          `${ANSI.cyan}================================================${ANSI.reset}\n` +
          ` [공지] 무한대전 Node.js 웹 게이트웨이에 접속되었습니다.\n` +
          ` [안내] '도움말' 또는 '환영'으로 명령어를 확인할 수 있습니다.\n` +
          `${ANSI.cyan}================================================${ANSI.reset}\n` +
          '\n[엔터]를 누르십시요.'
      );
      return;
    }
    if (!raw.trim()) {
      session.sink.send('암호를 입력해 주십시요: ');
      return;
    }
    session.passwordFailures++;
    if (session.passwordFailures >= 3) {
      session.sink.send(`\n${ANSI.red}암호가 틀립니다. 접속을 끊습니다.${ANSI.reset}\n`);
      session.sink.close();
      return;
    }
    session.sink.send('\n암호가 틀립니다. 다시 입력하십시요.\n암호를 다시 입력하세요: ');
  }

  private handleCreateConfirm(session: SessionState, raw: string): void {
    const trimmed = raw.trim().toLowerCase();
    if (trimmed === '예' || trimmed.startsWith('y')) {
      session.step = 'create_enter';
      session.sink.send('\n[엔터]를 누르십시요.');
      return;
    }
    session.draft = {};
    session.step = 'name';
    session.sink.send('당신의 이름은 무엇입니까? ');
  }

  private handleCreateGender(session: SessionState, raw: string): void {
    const trimmed = raw.trim();
    if (trimmed.startsWith('남')) {
      session.draft.gender = '남자';
    } else if (trimmed.startsWith('여')) {
      session.draft.gender = '여자';
    } else {
      session.sink.send('입력이 잘못되었습니다.\n\n당신은 남자입니까, 여자입니까(남자/여자)? ');
      return;
    }
    session.step = 'create_class';
    session.sink.send(
      '\n다음과 같은 직업이 있습니다.\n' +
        '1.자  객  2.권법가  3.불제자  4.검  사\n' +
        '5.도술사  6.무  사  7.포  졸  8.도  둑\n' +
        '직업을 고르세요: '
    );
  }

  private handleCreateClass(session: SessionState, raw: string): void {
    const idx = parseInt(raw.trim(), 10);
    if (Number.isNaN(idx) || idx < 1 || idx > CLASSES.length) {
      session.sink.send('직업을 고르세요: ');
      return;
    }
    session.draft.className = CLASSES[idx - 1];
    session.step = 'create_stats';
    session.sink.send(
      '\n당신은 54점으로 다음 5가지 능력치를 구성할 수 있습니다.\n' +
        '5이상 18이하의 수치로 ## ## ## ## ##의 형식으로 5가지 능력치를 적어주십시요.\n' +
        '능력: 힘 민첩 맷집 지식 신앙심\n예: 12 10 12 10 10\n\n: '
    );
  }

  private handleCreateStats(session: SessionState, raw: string): void {
    const parts = raw.trim().split(/\s+/).filter(Boolean);
    if (parts.length < 5) {
      session.sink.send('5가지 능력치 모두를 위의 형식대로 적어 주십시요.\n: ');
      return;
    }
    const nums = parts.slice(0, 5).map((v) => parseInt(v, 10));
    if (nums.some((n) => Number.isNaN(n) || n < 5 || n > 18)) {
      session.sink.send('각 능력치는 5이상 18이하로 설정해야 합니다.\n: ');
      return;
    }
    const sum = nums.reduce((acc, n) => acc + n, 0);
    if (sum > 54) {
      session.sink.send('각 능력치의 합이 54점을 초과할 수 없습니다.\n: ');
      return;
    }
    session.draft.stats = {
      str: nums[0],
      dex: nums[1],
      con: nums[2],
      int: nums[3],
      pie: nums[4],
    };
    session.step = 'create_weapon';
    session.sink.send('\n당신에게 익숙한 무기를 고르십시요.\n1.도   2.검   3.봉   4.창   5.궁.\n: ');
  }

  private handleCreateWeapon(session: SessionState, raw: string): void {
    const idx = parseInt(raw.trim(), 10);
    if (Number.isNaN(idx) || idx < 1 || idx > WEAPONS.length) {
      session.sink.send('다시 고르세요.\n: ');
      return;
    }
    session.draft.weaponProf = WEAPONS[idx - 1];
    session.step = 'create_alignment';
    session.sink.send(
      '\n선한 구성원은 다른 사람을 공격하지 못하고 공격 받을 수도 없으며\n' +
        '그러나 악한 구성원은 공격할 수도 있고 물건을 훔칠 수도 있습니다.\n' +
        '\n성향을 고르십시요(선함/악함): '
    );
  }

  private handleCreateAlignment(session: SessionState, raw: string): void {
    const trimmed = raw.trim();
    if (trimmed.startsWith('악')) {
      session.draft.alignment = '악함';
    } else if (trimmed.startsWith('선')) {
      session.draft.alignment = '선함';
    } else {
      session.sink.send('성향을 고르십시요(선함/악함): ');
      return;
    }
    session.step = 'create_race';
    session.sink.send(
      '\n다음과 같은 종족들이 있습니다.\n' +
        '1.난장이족  2.용 신 족  3.땅귀신족 4.요 괴 족\n' +
        '5.거 인 족  6.토 신 족  7.인 간 족 8.도깨비족\n' +
        '종족을 고르십시요: '
    );
  }

  private handleCreateRace(session: SessionState, raw: string): void {
    const idx = parseInt(raw.trim(), 10);
    if (Number.isNaN(idx) || idx < 1 || idx > RACES.length) {
      session.sink.send('\n종족을 고르십시요: ');
      return;
    }
    session.draft.raceName = RACES[idx - 1];
    session.step = 'create_password';
    session.sink.send('\n새 암호를 넣으십시요(3자이상 14자이하): ');
  }

  private handleCreatePassword(session: SessionState, raw: string): void {
    if (raw.length > 14) {
      session.sink.send('입력된 암호가 너무 깁니다.\n암호를 다시 넣으십시요(3자이상 14자이하): ');
      return;
    }
    if (raw.length < 3) {
      session.sink.send('입력된 암호가 너무 짧습니다.\n암호를 다시 넣으십시요(3자이상 14자이하): ');
      return;
    }
    const draft = session.draft;
    const candidateName = draft.name ?? '모험가';
    if (this.players.has(candidateName)) {
      session.draft = {};
      session.step = 'name';
      session.sink.send('이미 사용 중인 이름입니다. 다른 이름을 입력해 주세요.\n당신의 이름은 무엇입니까? ');
      return;
    }
    if (this.players.size >= MAX_PLAYERS) {
      session.draft = {};
      session.step = 'name';
      session.sink.send('서버에 등록 가능한 최대 캐릭터 수에 도달했습니다.\n당신의 이름은 무엇입니까? ');
      return;
    }
    const player: PlayerRecord = {
      name: candidateName,
      password: raw,
      gender: draft.gender ?? '남자',
      className: draft.className ?? '검사',
      raceName: draft.raceName ?? '인간족',
      alignment: draft.alignment ?? '선함',
      weaponProf: draft.weaponProf ?? '검',
      level: 1,
      xp: 0,
      hp: 55,
      maxHp: 55,
      mp: 45,
      maxMp: 45,
      gold: 1000,
      stats: draft.stats ?? { str: 12, dex: 10, con: 12, int: 10, pie: 10 },
      roomId: 'room:00001',
      inventory: [
        {
          id: `item:potion:${Date.now()}`,
          name: '초보자 포션',
          description: '마시면 체력을 30 회복시켜 주는 붉은 물약입니다.',
          kind: 'potion',
          healHp: 30,
          value: 50,
        },
      ],
      equippedWeapon: null,
      equippedArmor: null,
    };
    this.players.set(player.name, player);
    session.playerName = player.name;
    session.draft = {};
    session.step = 'news_wait';
    this.broadcastAll(
      `\n${ANSI.brightYellow}### 새로운 무한 가족(${player.name})입니다. 많이 지켜봐 주세요.${ANSI.reset}\n`,
      session.id
    );
    session.sink.send(
      `\n${ANSI.brightGreen}무한에 접속했습니다.${ANSI.reset}\n` +
        '[환영]이라고 치시면 초보자 분들에게 도움이 되는 많은 정보를 얻을 수 있습니다.\n' +
        '### 새로운 무한 가족입니다. 많이 지켜봐 주세요.\n\n[엔터]를 누르십시요.'
    );
  }

  private enterGame(session: SessionState): void {
    const player = this.currentPlayer(session);
    if (!player) {
      session.step = 'name';
      session.sink.send('당신의 이름은 무엇입니까? ');
      return;
    }
    session.step = 'playing';
    this.broadcastToRoom(
      player.roomId,
      `\n${ANSI.gray}${player.name}님이 무한 세계에 들어왔습니다.${ANSI.reset}\n`,
      session.id
    );
    session.sink.send('\n' + this.renderRoom(player.roomId, session.id) + '\n> ');
  }

  private handleBoardTitle(session: SessionState, raw: string): void {
    const title = raw.trim().slice(0, MAX_BOARD_TITLE_LEN);
    if (!title || title === '!!') {
      session.step = 'playing';
      session.sink.send('글 작성을 취소했습니다.\n> ');
      return;
    }
    session.boardDraftTitle = title;
    session.boardDraftLines = [];
    session.step = 'board_body';
    session.sink.send("본문을 입력하세요. 마칠 때는 새 줄에 '.'을, 취소하려면 '!!'을 입력하세요:\n");
  }

  private handleBoardBody(session: SessionState, raw: string): void {
    const trimmed = raw.trim();
    if (trimmed === '!!') {
      session.step = 'playing';
      session.boardDraftTitle = '';
      session.boardDraftLines = [];
      session.sink.send('글 작성을 취소했습니다.\n> ');
      return;
    }
    if (trimmed === '.') {
      const player = this.currentPlayer(session);
      const now = new Date();
      const mm = String(now.getMonth() + 1).padStart(2, '0');
      const dd = String(now.getDate()).padStart(2, '0');
      const post: BoardPost = {
        id: this.nextPostId++,
        author: player?.name ?? '모험가',
        date: `${mm}/${dd}`,
        views: 1,
        title: session.boardDraftTitle,
        body: session.boardDraftLines.join('\n') || '(내용 없음)',
      };
      this.boardPosts.push(post);
      if (this.boardPosts.length > MAX_BOARD_POSTS) {
        this.boardPosts.splice(0, this.boardPosts.length - MAX_BOARD_POSTS);
      }
      this.boardListCache = null;
      session.step = 'playing';
      session.boardDraftTitle = '';
      session.boardDraftLines = [];
      session.sink.send(`${ANSI.brightGreen}게시판에 글(#${post.id})이 등록되었습니다.${ANSI.reset}\n> `);
      return;
    }
    if (session.boardDraftLines.length >= MAX_BOARD_DRAFT_LINES) {
      session.sink.send(`본문은 최대 ${MAX_BOARD_DRAFT_LINES}줄까지 입력할 수 있습니다. '.'으로 저장하거나 '!!'로 취소하세요.\n`);
      return;
    }
    session.boardDraftLines.push(raw.slice(0, MAX_BOARD_LINE_LEN));
  }

  private handleSuicideConfirm(session: SessionState, raw: string): void {
    const trimmed = raw.trim().toLowerCase();
    const player = this.currentPlayer(session);
    if (!player) {
      session.step = 'name';
      return;
    }
    if (trimmed === '예' || trimmed.startsWith('y')) {
      if (player.name === '인제로') {
        session.step = 'playing';
        session.sink.send(
          `${ANSI.yellow}기본 체험 계정 '인제로'는 보호되어 삭제할 수 없습니다.${ANSI.reset}\n> `
        );
        return;
      }
      this.players.delete(player.name);
      session.sink.send(`${ANSI.red}${player.name} 캐릭터가 삭제되었습니다. 접속을 종료합니다.${ANSI.reset}\n`);
      session.sink.close();
      return;
    }
    session.step = 'playing';
    session.sink.send('자살 신청을 취소했습니다.\n> ');
  }

  private handleGameCommand(session: SessionState, raw: string): void {
    const player = this.currentPlayer(session);
    if (!player) {
      session.step = 'name';
      session.sink.send('당신의 이름은 무엇입니까? ');
      return;
    }

    const input = raw.trim();
    if (!input) {
      session.sink.send('> ');
      return;
    }

    const room = this.rooms.get(player.roomId);
    if (!room) {
      player.roomId = 'room:00001';
      session.sink.send(this.renderRoom(player.roomId, session.id) + '\n> ');
      return;
    }

    const resolution = resolveCommand(input, player, room);

    if (resolution.kind === 'ambiguous') {
      session.sink.send(
        `${ANSI.yellow}명령어가 모호합니다. 다음 중 하나를 더 정확히 입력해 주세요: ${resolution.candidates.join(', ')}${ANSI.reset}\n> `
      );
      return;
    }

    if (resolution.kind === 'unknown') {
      session.sink.send("무슨 말인지 모르겠습니다. ('도움말'을 입력해 보세요)\n> ");
      return;
    }

    const { commandId, target, tokens } = resolution;

    switch (commandId) {
      case 'move': {
        const mapped = DIRECTION_ALIASES[target.toLowerCase()] ?? DIRECTION_ALIASES[target] ?? target;
        const resolvedExit =
          room.exits[mapped] !== undefined
            ? mapped
            : Object.keys(room.exits).find((exit) => exit.startsWith(mapped)) ?? mapped;
        this.movePlayer(session, player, resolvedExit);
        return;
      }
      case 'look':
        this.handleLook(session, player, room, target);
        return;
      case 'status':
        session.sink.send(this.renderStatus(player, room) + '\n> ');
        return;
      case 'inventory':
        session.sink.send(this.renderInventory(player) + '\n> ');
        return;
      case 'who':
        session.sink.send(this.renderWho() + '\n> ');
        return;
      case 'save':
        session.sink.send(`${ANSI.brightGreen}[저장] ${player.name}님의 캐릭터 정보가 저장되었습니다.${ANSI.reset}\n> `);
        return;
      case 'help':
        session.sink.send(this.renderHelp() + '\n> ');
        return;
      case 'welcome':
        session.sink.send(this.renderWelcome() + '\n> ');
        return;
      case 'rest':
        player.hp = player.maxHp;
        player.mp = player.maxMp;
        session.sink.send(
          `${ANSI.brightGreen}잠시 숨을 고르며 휴식했습니다. 체력(${player.hp}/${player.maxHp})과 도력(${player.mp}/${player.maxMp})이 모두 회복되었습니다.${ANSI.reset}\n> `
        );
        return;
      case 'flee': {
        const exitKeys = Object.keys(room.exits);
        if (exitKeys.length === 0) {
          session.sink.send(`${ANSI.red}도망칠 출구가 없습니다!${ANSI.reset}\n> `);
          return;
        }
        const chosen = exitKeys[0];
        session.sink.send(`${ANSI.yellow}서둘러 ${chosen} 방향으로 도망칩니다!${ANSI.reset}\n`);
        this.movePlayer(session, player, chosen);
        return;
      }
      case 'suicide':
        session.step = 'suicide_confirm';
        session.sink.send(
          `${ANSI.brightRed}경고: 캐릭터가 영구적으로 삭제됩니다. 정말로 자살하시겠습니까(예/아니오)? ${ANSI.reset}`
        );
        return;
      case 'time': {
        const now = KST_TIME_FORMATTER.format(new Date());
        session.sink.send(`현재 무한 세계 시각: ${ANSI.cyan}${now}${ANSI.reset}\n> `);
        return;
      }
      case 'where':
        session.sink.send(`현재 위치: ${ANSI.brightCyan}${room.name}${ANSI.reset}\n> `);
        return;
      case 'talk':
        this.handleTalk(session, room, target);
        return;
      case 'say':
      case 'chat': {
        const msg = target.trim();
        if (!msg) {
          session.sink.send('무슨 말을 하시겠습니까?\n> ');
          return;
        }
        if (commandId === 'chat') {
          session.sink.send(`${ANSI.magenta}[잡담] 당신: ${msg}${ANSI.reset}\n> `);
          this.broadcastAll(`\n${ANSI.magenta}[잡담] ${player.name}: ${msg}${ANSI.reset}\n> `, session.id);
        } else {
          session.sink.send(`${ANSI.brightCyan}당신이 말합니다: ${msg}${ANSI.reset}\n> `);
          this.broadcastToRoom(
            player.roomId,
            `\n${ANSI.brightCyan}${player.name}님이 말합니다: ${msg}${ANSI.reset}\n> `,
            session.id
          );
        }
        return;
      }
      case 'board_write':
        if (player.roomId !== 'room:00001') {
          session.sink.send('게시판이 있는 통계 무한 광장에서만 글을 쓸 수 있습니다.\n> ');
          return;
        }
        session.step = 'board_title';
        session.sink.send('글 제목을 입력하세요 (취소하려면 !!): ');
        return;
      case 'board_read':
        this.handleBoardRead(session, tokens);
        return;
      case 'attack':
        this.handleAttack(session, player, room, target);
        return;
      case 'get':
        this.handleGetItem(session, player, room, target);
        return;
      case 'drop':
        this.handleDropItem(session, player, room, target);
        return;
      case 'give':
        this.handleGiveItem(session, player, room, target);
        return;
      case 'equip':
        this.handleEquipItem(session, player, target);
        return;
      case 'unequip':
        this.handleUnequipItem(session, player, target);
        return;
      case 'drink':
        this.handleUsePotion(session, player, target);
        return;
      case 'quit':
        session.sink.send(`${ANSI.cyan}안녕히 가십시요. 무한대전에서 접속을 종료합니다.${ANSI.reset}\n`);
        session.sink.close();
        return;
    }
  }

  private movePlayer(session: SessionState, player: PlayerRecord, exitName: string): void {
    const currentRoom = this.rooms.get(player.roomId);
    if (!currentRoom) return;
    const nextRoomId = currentRoom.exits[exitName];
    if (!nextRoomId || !this.rooms.has(nextRoomId)) {
      session.sink.send(`${ANSI.gray}그 방향(${exitName})으로는 갈 수 없습니다.${ANSI.reset}\n> `);
      return;
    }
    this.broadcastToRoom(
      player.roomId,
      `\n${ANSI.gray}${player.name}님이 ${exitName} 방향으로 이동했습니다.${ANSI.reset}\n`,
      session.id
    );
    player.roomId = nextRoomId;
    const destRoom = this.rooms.get(nextRoomId);
    const respawnFactory = ROOM_POTION_RESPAWNS[nextRoomId];
    if (destRoom && respawnFactory && destRoom.items.length < MAX_ROOM_ITEMS) {
      const template = respawnFactory();
      if (!destRoom.items.some((i) => i.name === template.name)) {
        destRoom.items.push(template);
      }
    }
    this.broadcastToRoom(
      player.roomId,
      `\n${ANSI.gray}${player.name}님이 이곳에 도착했습니다.${ANSI.reset}\n`,
      session.id
    );
    session.sink.send(this.renderRoom(player.roomId, session.id) + '\n> ');
  }

  private handleLook(session: SessionState, player: PlayerRecord, room: Room, target: string): void {
    if (!target) {
      session.sink.send(this.renderRoom(player.roomId, session.id) + '\n> ');
      return;
    }
    const npc = room.npcs.find((n) => n.name.includes(target));
    if (npc) {
      session.sink.send(`${ANSI.brightYellow}${npc.name}${ANSI.reset}\n${npc.description}\n> `);
      return;
    }
    const mon = room.monsters.find((m) => m.name.includes(target));
    if (mon) {
      session.sink.send(
        `${ANSI.brightRed}${mon.name} (Lv.${mon.level}, HP ${mon.hp}/${mon.maxHp})${ANSI.reset}\n${mon.description}\n> `
      );
      return;
    }
    const item =
      room.items.find((i) => i.name.includes(target)) ??
      player.inventory.find((i) => i.name.includes(target));
    if (item) {
      let out = `${ANSI.brightCyan}${item.name}${ANSI.reset}\n${item.description}`;
      if (item.contents && item.contents.length > 0) {
        out += `\n내용물: ${item.contents.join(', ')}`;
      }
      session.sink.send(out + '\n> ');
      return;
    }
    session.sink.send(`'${target}'을(를) 찾을 수 없습니다.\n> `);
  }

  private handleTalk(session: SessionState, room: Room, target: string): void {
    const npc = target ? room.npcs.find((n) => n.name.includes(target)) : room.npcs[0];
    if (!npc) {
      session.sink.send('이곳에는 대화할 인물이 없습니다.\n> ');
      return;
    }
    session.sink.send(`${ANSI.brightYellow}${npc.dialogue.join('\n')}${ANSI.reset}\n> `);
  }

  private handleBoardRead(session: SessionState, tokens: string[]): void {
    const numToken = tokens.find((t) => /^\d+$/.test(t));
    if (numToken) {
      const id = parseInt(numToken, 10);
      const post = this.boardPosts.find((p) => p.id === id);
      if (!post) {
        session.sink.send(`${id}번 글을 찾을 수 없습니다.\n> `);
        return;
      }
      post.views++;
      this.boardListCache = null;
      session.sink.send(
        `${ANSI.cyan}---------------------------------------------------------------${ANSI.reset}\n` +
          `번호: ${post.id} | 올린이: ${post.author} | 날짜: ${post.date} | 조회: ${post.views}\n` +
          `제목: ${ANSI.brightYellow}${post.title}${ANSI.reset}\n` +
          `${ANSI.cyan}---------------------------------------------------------------${ANSI.reset}\n` +
          `${post.body}\n` +
          `${ANSI.cyan}---------------------------------------------------------------${ANSI.reset}\n> `
      );
      return;
    }
    if (!this.boardListCache) {
      const visible =
        this.boardPosts.length > MAX_BOARD_DISPLAY
          ? this.boardPosts.slice(-MAX_BOARD_DISPLAY)
          : this.boardPosts;
      const lines = [
        `${ANSI.brightCyan}번호 올린이       날짜   조회 제목${ANSI.reset}`,
        '---------------------------------------------------------------',
        ...visible.map(
          (p) => `${String(p.id).padStart(4, ' ')} ${p.author.padEnd(10, ' ')} ${p.date} ${String(p.views).padStart(5, ' ')} ${p.title}`
        ),
        this.boardPosts.length > MAX_BOARD_DISPLAY
          ? `(최근 ${MAX_BOARD_DISPLAY}건 표시 / 전체 ${this.boardPosts.length}건) 글을 읽으려면 '게시판 <번호>', 새 글을 쓰려면 '써'를 입력하세요.`
          : "글을 읽으려면 '게시판 <번호>', 새 글을 쓰려면 '써'를 입력하세요.",
      ];
      this.boardListCache = lines.join('\n') + '\n> ';
    }
    session.sink.send(this.boardListCache);
  }

  private handleAttack(session: SessionState, player: PlayerRecord, room: Room, target: string): void {
    const monster = target
      ? room.monsters.find((m) => m.name.includes(target))
      : room.monsters[0];
    if (!monster) {
      session.sink.send('이곳에는 공격할 몬스터가 없습니다. (동쪽 수련장이나 지하 던전을 가보세요)\n> ');
      return;
    }
    const weaponAtk = player.equippedWeapon?.attack ?? 0;
    const armorDef = player.equippedArmor?.defense ?? 0;
    const playerDmg = Math.max(4, Math.floor(player.stats.str / 2) + weaponAtk + player.level * 2);
    monster.hp = Math.max(0, monster.hp - playerDmg);

    const out: string[] = [
      `${ANSI.brightYellow}당신이 ${monster.name}에게 ${playerDmg}의 피해를 입혔습니다!${ANSI.reset}`,
    ];

    if (monster.hp <= 0) {
      if (player.level < MAX_LEVEL) {
        player.xp += monster.xp;
      } else {
        player.xp = 0;
      }
      player.gold = Math.min(MAX_GOLD, player.gold + monster.gold);
      out.push(
        `${ANSI.brightGreen}${monster.name}을(를) 쓰러뜨렸습니다! (+${player.level < MAX_LEVEL ? monster.xp : 0} 경험치, +${monster.gold} 냥)${ANSI.reset}`
      );
      while (player.level < MAX_LEVEL && player.xp >= player.level * 100) {
        player.xp -= player.level * 100;
        player.level++;
        player.maxHp += 10;
        player.hp = player.maxHp;
        player.maxMp += 6;
        player.mp = player.maxMp;
        out.push(
          `${ANSI.brightCyan}*** 레벨 업! 레벨 ${player.level}이(가) 되었습니다! 체력과 도력이 회복됩니다. ***${ANSI.reset}`
        );
      }
      if (player.level >= MAX_LEVEL) {
        player.xp = 0;
      }
      // Respawn monster with full HP so subsequent visits stay playable
      monster.hp = monster.maxHp;
    } else {
      const monsterDmg = Math.max(1, monster.attack - armorDef);
      if (player.hp - monsterDmg <= 0) {
        player.hp = Math.max(1, Math.floor(player.maxHp / 2));
        monster.hp = monster.maxHp;
        player.roomId = 'room:00001';
        out.push(
          `${ANSI.brightRed}${monster.name}의 일격에 쓰러졌습니다! 통계 무한 광장에서 정신을 차립니다. (체력: ${player.hp}/${player.maxHp})${ANSI.reset}`
        );
        out.push(this.renderRoom(player.roomId, session.id));
      } else {
        player.hp -= monsterDmg;
        out.push(
          `${ANSI.brightRed}${monster.name}의 반격! ${monsterDmg}의 피해를 입었습니다. (남은 체력: ${player.hp}/${player.maxHp}, ${monster.name} HP: ${monster.hp}/${monster.maxHp})${ANSI.reset}`
        );
      }
    }
    session.sink.send(out.join('\n') + '\n> ');
  }

  private handleGetItem(session: SessionState, player: PlayerRecord, room: Room, target: string): void {
    if (!target) {
      session.sink.send('무엇을 주우시겠습니까?\n> ');
      return;
    }
    const idx = findBestItemIndex(room.items, target);
    if (idx === -1) {
      session.sink.send(`바닥에 '${target}'이(가) 없습니다.\n> `);
      return;
    }
    const item = room.items[idx];
    if (item.kind === 'container' || item.kind === 'misc') {
      session.sink.send(`${item.name}은(는) 너무 무거워서 들 수 없습니다.\n> `);
      return;
    }
    if (player.inventory.length >= MAX_INVENTORY_ITEMS) {
      session.sink.send('소지품이 가득 차서 더 이상 주울 수 없습니다.\n> ');
      return;
    }
    room.items.splice(idx, 1);
    player.inventory.push(item);
    session.sink.send(`${ANSI.brightGreen}${item.name}을(를) 주웠습니다.${ANSI.reset}\n> `);
  }

  private handleDropItem(session: SessionState, player: PlayerRecord, room: Room, target: string): void {
    if (!target) {
      session.sink.send('무엇을 버리시겠습니까?\n> ');
      return;
    }
    const idx = findBestItemIndex(player.inventory, target);
    if (idx === -1) {
      session.sink.send(`소지품에 '${target}'이(가) 없습니다.\n> `);
      return;
    }
    if (room.items.length >= MAX_ROOM_ITEMS) {
      session.sink.send('이곳 바닥이 가득 차서 물건을 더 내려놓을 수 없습니다.\n> ');
      return;
    }
    const [item] = player.inventory.splice(idx, 1);
    room.items.push(item);
    session.sink.send(`${item.name}을(를) 바닥에 내려놓았습니다.\n> `);
  }

  private handleGiveItem(session: SessionState, player: PlayerRecord, room: Room, target: string): void {
    if (!target) {
      session.sink.send('무엇을 건네주시겠습니까?\n> ');
      return;
    }
    const npc = room.npcs[0];
    if (!npc) {
      session.sink.send('이곳에는 물건을 건네줄 인물이 없습니다.\n> ');
      return;
    }
    const idx = findBestItemIndex(player.inventory, target);
    if (idx === -1) {
      session.sink.send(`소지품에 '${target}'이(가) 없습니다.\n> `);
      return;
    }
    const [item] = player.inventory.splice(idx, 1);
    session.sink.send(
      `${ANSI.brightYellow}${npc.name}에게 ${item.name}을(를) 건네주었습니다.${ANSI.reset}\n> `
    );
  }

  private handleEquipItem(session: SessionState, player: PlayerRecord, target: string): void {
    if (!target) {
      session.sink.send('무엇을 착용하시겠습니까?\n> ');
      return;
    }
    const idx = findBestItemIndex(player.inventory, target);
    if (idx === -1) {
      session.sink.send(`소지품에 '${target}'이(가) 없습니다.\n> `);
      return;
    }
    const item = player.inventory[idx];
    if (item.kind === 'weapon') {
      if (player.equippedWeapon) player.inventory.push(player.equippedWeapon);
      player.inventory.splice(idx, 1);
      player.equippedWeapon = item;
      session.sink.send(`${ANSI.brightCyan}${item.name}을(를) 무장했습니다. (공격력 +${item.attack ?? 0})${ANSI.reset}\n> `);
      return;
    }
    if (item.kind === 'armor') {
      if (player.equippedArmor) player.inventory.push(player.equippedArmor);
      player.inventory.splice(idx, 1);
      player.equippedArmor = item;
      session.sink.send(`${ANSI.brightCyan}${item.name}을(를) 착용했습니다. (방어력 +${item.defense ?? 0})${ANSI.reset}\n> `);
      return;
    }
    session.sink.send(`${item.name}은(는) 착용할 수 있는 장비가 아닙니다.\n> `);
  }

  private handleUnequipItem(session: SessionState, player: PlayerRecord, target: string): void {
    if (player.equippedWeapon && (!target || player.equippedWeapon.name.includes(target))) {
      if (player.inventory.length >= MAX_INVENTORY_ITEMS) {
        session.sink.send('소지품이 가득 차서 장비를 해제할 수 없습니다.\n> ');
        return;
      }
      const item = player.equippedWeapon;
      player.equippedWeapon = null;
      player.inventory.push(item);
      session.sink.send(`${ANSI.cyan}${item.name}을(를) 해제했습니다.${ANSI.reset}\n> `);
      return;
    }
    if (player.equippedArmor && (!target || player.equippedArmor.name.includes(target))) {
      if (player.inventory.length >= MAX_INVENTORY_ITEMS) {
        session.sink.send('소지품이 가득 차서 장비를 해제할 수 없습니다.\n> ');
        return;
      }
      const item = player.equippedArmor;
      player.equippedArmor = null;
      player.inventory.push(item);
      session.sink.send(`${ANSI.cyan}${item.name}을(를) 해제했습니다.${ANSI.reset}\n> `);
      return;
    }
    session.sink.send(target ? `장착 중인 '${target}'을(를) 찾을 수 없습니다.\n> ` : '해제할 장비가 없습니다.\n> ');
  }

  private handleUsePotion(session: SessionState, player: PlayerRecord, target: string): void {
    const idx = target
      ? player.inventory.findIndex((i) => i.kind === 'potion' && i.name.includes(target))
      : player.inventory.findIndex((i) => i.kind === 'potion');
    if (idx === -1) {
      session.sink.send('마실 수 있는 포션이나 약초가 없습니다.\n> ');
      return;
    }
    const [item] = player.inventory.splice(idx, 1);
    if (item.healHp) {
      player.hp = Math.min(player.maxHp, player.hp + item.healHp);
    }
    if (item.healMp) {
      player.mp = Math.min(player.maxMp, player.mp + item.healMp);
    }
    session.sink.send(
      `${ANSI.brightGreen}${item.name}을(를) 복용했습니다. (체력 ${player.hp}/${player.maxHp}, 도력 ${player.mp}/${player.maxMp})${ANSI.reset}\n> `
    );
  }

  private renderRoom(roomId: string, viewerSessionId: string): string {
    const room = this.rooms.get(roomId);
    if (!room) return '알 수 없는 공간입니다.';

    const lines: string[] = [];
    lines.push(`${ANSI.bold}${ANSI.brightCyan}[ ${room.name} ]${ANSI.reset}`);
    if (room.ascii) {
      lines.push(`${ANSI.green}${room.ascii}${ANSI.reset}`);
    }
    lines.push(room.description);

    const exitList = Object.keys(room.exits).join(', ');
    lines.push(`${ANSI.brightYellow}[ 출구 : ${exitList} ]${ANSI.reset}`);

    if (room.items.length > 0) {
      lines.push(`${ANSI.cyan}보이는 물건: ${room.items.map((i) => i.name).join(', ')}${ANSI.reset}`);
    }
    if (room.npcs.length > 0) {
      lines.push(`${ANSI.brightGreen}NPC: ${room.npcs.map((n) => n.name).join(', ')}${ANSI.reset}`);
    }
    if (room.monsters.length > 0) {
      lines.push(
        `${ANSI.brightRed}몬스터: ${room.monsters.map((m) => `${m.name}(Lv.${m.level})`).join(', ')}${ANSI.reset}`
      );
    }

    const others: string[] = [];
    for (const s of this.sessions.values()) {
      if (s.id === viewerSessionId || !s.playerName || s.step !== 'playing') continue;
      const p = this.players.get(s.playerName);
      if (p && p.roomId === roomId) {
        others.push(p.name);
      }
    }
    if (others.length > 0) {
      lines.push(`${ANSI.magenta}함께 있는 모험가: ${others.join(', ')}${ANSI.reset}`);
    }

    return lines.join('\n');
  }

  private renderStatus(player: PlayerRecord, room: Room): string {
    const xpDisplay = player.level >= MAX_LEVEL ? 'MAX' : `${player.xp}/${player.level * 100}`;
    return [
      `${ANSI.brightCyan}================ [ 캐릭터 상태 ] ================${ANSI.reset}`,
      ` 이름: ${ANSI.bold}${player.name}${ANSI.reset} (${player.gender} / ${player.raceName} / ${player.className} / ${player.alignment})`,
      ` 레벨: ${ANSI.brightYellow}${player.level}${ANSI.reset}   경험치: ${xpDisplay}   소지금: ${ANSI.yellow}${GOLD_FORMATTER.format(player.gold)} 냥${ANSI.reset}`,
      ` 체력: ${ANSI.brightGreen}${player.hp}/${player.maxHp}${ANSI.reset}   도력: ${ANSI.brightCyan}${player.mp}/${player.maxMp}${ANSI.reset}`,
      ` 능력치: 힘 ${player.stats.str} | 민첩 ${player.stats.dex} | 맷집 ${player.stats.con} | 지식 ${player.stats.int} | 신앙심 ${player.stats.pie}`,
      ` 현재 위치: ${room.name}`,
      `${ANSI.brightCyan}=================================================${ANSI.reset}`,
    ].join('\n');
  }

  private renderInventory(player: PlayerRecord): string {
    const invLines =
      player.inventory.length > 0
        ? player.inventory.map((i, idx) => `  ${idx + 1}. ${i.name} - ${i.description}`)
        : ['  (소지품이 비어 있습니다)'];
    const equipLines = [
      `  무기: ${player.equippedWeapon ? `${player.equippedWeapon.name} (공격력 +${player.equippedWeapon.attack ?? 0})` : '없음'}`,
      `  방어구: ${player.equippedArmor ? `${player.equippedArmor.name} (방어력 +${player.equippedArmor.defense ?? 0})` : '없음'}`,
    ];
    return [
      `${ANSI.brightCyan}[ 소지품 ]${ANSI.reset}`,
      ...invLines,
      `${ANSI.brightYellow}[ 장착 장비 ]${ANSI.reset}`,
      ...equipLines,
    ].join('\n');
  }

  private renderWho(): string {
    const online: string[] = [];
    for (const s of this.sessions.values()) {
      if (s.playerName && (s.step === 'playing' || s.step === 'board_title' || s.step === 'board_body' || s.step === 'suicide_confirm')) {
        const p = this.players.get(s.playerName);
        if (p) {
          const roomName = this.rooms.get(p.roomId)?.name ?? '';
          online.push(` - ${ANSI.brightCyan}${p.name}${ANSI.reset} (Lv.${p.level} ${p.className}, ${roomName})`);
        }
      }
    }
    return [`${ANSI.brightYellow}접속자 (${online.length}명):${ANSI.reset}`, ...(online.length > 0 ? online : [' (접속 중인 플레이어 없음)'])].join('\n');
  }

  private renderHelp(): string {
    return [
      `${ANSI.brightCyan}==================== [ 무한대전 도움말 ] ====================${ANSI.reset}`,
      ` 이동: 동, 서, 남, 북, 위, 밑, <출구이름> (예: 백화점)`,
      ` 탐색: 봐, <대상> 봐, <NPC> 대화, 게시판, 게시판 <번호>, 써`,
      ` 정보: 상태, 인벤, 접속자, 어디, 시간, 환영`,
      ` 전투: <몬스터> 공격 (예: 들개 공격), 도망, 휴식`,
      ` 물건: <물건> 주워, <물건> 버려, <장비> 입어, <포션> 마셔`,
      ` 소통: <내용> 말, <내용> 잡담`,
      ` 기타: 저장, 목매달기, 종료`,
      `${ANSI.brightCyan}=============================================================${ANSI.reset}`,
    ].join('\n');
  }

  private renderWelcome(): string {
    return [
      `${ANSI.brightYellow}*** 무한대전 초보자 안내 ***${ANSI.reset}`,
      '1. 현재 위치인 [통계 무한 광장]에서 방향 키패드나 동/서/남/북/위/밑으로 이동할 수 있습니다.',
      "2. '동'으로 이동하면 [동쪽 수련장]이 나오며 '들개 공격'으로 전투를 경험할 수 있습니다.",
      "3. '상태'로 체력과 경험치를, '인벤'으로 소지품을 확인하고 '수련용 목검 입어'로 장비를 착용해 보세요.",
      "4. '계석치무 대화'나 '게시판' 명령어로 세계관과 팁을 확인할 수 있습니다.",
    ].join('\n');
  }

  private disconnectDuplicateSessions(playerName: string, excludeSessionId: string): void {
    const duplicates: SessionState[] = [];
    for (const s of this.sessions.values()) {
      if (
        s.id !== excludeSessionId &&
        s.playerName === playerName &&
        (s.step === 'news_wait' || isInGameStep(s.step))
      ) {
        duplicates.push(s);
      }
    }
    for (const dup of duplicates) {
      dup.sink.send(`\n${ANSI.yellow}다른 곳에서 접속하여 기존 연결을 종료합니다.${ANSI.reset}\n`);
      dup.sink.close();
      this.sessions.delete(dup.id);
    }
  }

  private currentPlayer(session: SessionState): PlayerRecord | undefined {
    return session.playerName ? this.players.get(session.playerName) : undefined;
  }

  private broadcastToRoom(roomId: string, message: string, excludeSessionId?: string): void {
    for (const s of this.sessions.values()) {
      if (s.id === excludeSessionId || !s.playerName || s.step !== 'playing') continue;
      const p = this.players.get(s.playerName);
      if (p && p.roomId === roomId) {
        s.sink.send(message);
      }
    }
  }

  private broadcastAll(message: string, excludeSessionId?: string): void {
    for (const s of this.sessions.values()) {
      if (s.id === excludeSessionId || s.step !== 'playing') continue;
      s.sink.send(message);
    }
  }
}
