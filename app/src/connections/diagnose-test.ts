// The connection check of one PC: the AIs' sign-in (#60).

import Constants from 'expo-constants';

import type { AgentClient } from '../api/client';
import type { Info } from '../api/types';
import { setLang } from '../i18n';
import { diagnose } from './diagnose';

const base: Info = {
  name: 'askorus-agent',
  version: '0.3.3',
  apiVersion: 1,
  hostname: 'MY-PC',
  os: 'windows',
  agents: [],
  capabilities: [],
  reserved: [],
  integrations: [],
} as unknown as Info;

const client = (info: Info) => ({ info: async () => info }) as unknown as AgentClient;

beforeEach(() => setLang('en'));

test('a signed-out AI fails the check and says how to sign in (#60)', async () => {
  const info = {
    ...base,
    agents: [
      { agent: 'claude', version: '2.1.325', available: true, capabilities: ['list', 'ask'], notices: ['claude_signed_out'] },
      { agent: 'codex', version: '0.167.1', available: true, capabilities: ['ask'], notices: ['codex_signed_out'] },
      // 11-18: OpenCode signs in per provider; the notice is about its model's.
      { agent: 'opencode', version: '2.2.7', available: true, capabilities: ['ask'], notices: ['opencode_signed_out'] },
    ],
  } as Info;
  const checks = await diagnose(client(info));
  const failed = checks.filter((c) => !c.ok).map((c) => c.text);
  expect(failed).toEqual([
    "Claude Code on the PC isn't signed in, so it can't answer. Run claude auth login in a terminal on the PC.",
    "Codex on the PC isn't signed in, so it can't answer. Run codex login in a terminal on the PC.",
    "OpenCode on the PC isn't signed in for its model, so it can't answer. Run opencode auth login in a terminal on the PC and pick the model's provider (OpenCode Go by default).",
  ]);
});

// R-118 (#62): on a Mac whose agent was started over SSH, Claude Code cannot
// read its sign-in; signing in again would not help, starting the agent
// again from the Mac's screen does. An older app (no hint words) or an AI
// without the hint keeps the usual line.
test('a Mac agent started over SSH says to start it again from the screen (#62)', async () => {
  const info = {
    ...base,
    agents: [
      { agent: 'claude', version: '2.1.325', available: true, capabilities: ['list', 'ask'], notices: ['claude_signed_out'], signInHint: 'mac_keychain' },
      { agent: 'codex', version: '0.167.1', available: true, capabilities: ['ask'], notices: ['codex_signed_out'], signInHint: 'some_newer_hint' },
    ],
  } as Info;
  const checks = await diagnose(client(info));
  const failed = checks.filter((c) => !c.ok);
  expect(failed.map((c) => c.text)).toEqual([
    "Claude Code on the PC can't read its sign-in: the agent was started outside the Mac's own screen (over SSH, for example), where the keychain is locked. On the Mac itself, open Terminal and run askorus-agent shutdown, then askorus-agent start.",
    "Codex on the PC isn't signed in, so it can't answer. Run codex login in a terminal on the PC.",
  ]);
  expect(failed.every((c) => c.ai)).toBe(true);
});

test('a sign-in that ends soon is a note with its day (#60)', async () => {
  const at = '2026-11-27T03:02:52Z';
  const info = {
    ...base,
    agents: [{ agent: 'claude', version: '2.1.325', available: true, capabilities: ['list', 'ask'], notices: ['claude_login_expiring'], loginExpiresAt: at }],
  } as Info;
  const checks = await diagnose(client(info));
  const note = checks.find((c) => c.note);
  expect(checks.every((c) => c.ok)).toBe(true);
  expect(note?.text).toBe(`Claude Code's sign-in on the PC ends on ${new Date(at).toLocaleDateString()}. Before then, run claude auth login in a terminal on the PC.`);
});

test('a missing AI says to install its CLI, and the line is marked for the guide (#60)', async () => {
  const info = {
    ...base,
    agents: [
      { agent: 'claude', available: false, capabilities: ['list'], notices: ['claude_not_found'] },
      { agent: 'codex', available: false, capabilities: [], notices: ['codex_not_found'] },
    ],
  } as Info;
  const checks = await diagnose(client(info));
  const ai = checks.filter((c) => c.ai).map((c) => c.text);
  expect(ai).toEqual([
    "Claude Code wasn't found on the PC. To use My PCs, install the Claude Code CLI on the PC and sign in.",
    'Codex: not on this PC (left out of asks). To use it, install the Codex CLI on the PC and sign in.',
  ]);
});

test('an AI that is signed in shows no sign-in line', async () => {
  const info = { ...base, agents: [{ agent: 'claude', version: '2.1.325', available: true, capabilities: ['list', 'ask'] }] } as Info;
  const checks = await diagnose(client(info));
  expect(checks.every((c) => c.ok && !c.note)).toBe(true);
  expect(checks.map((c) => c.text)).toContain('Claude Code 2.1.325');
});

// 11-18: the store updates the app on its own, the PC's agent only by hand.
// An agent older than the app still passes, with a note under its line.
test('an agent older than the app gets a note to update it; the same version none', async () => {
  const config = Constants.expoConfig as { version?: string } | null;
  const saved = config?.version;
  try {
    if (config) config.version = '0.4.0';
    const info = { ...base, agents: [{ agent: 'claude', version: '2.1.325', available: true, capabilities: ['list', 'ask'] }] } as Info;
    const checks = await diagnose(client(info));
    expect(checks.slice(2, 4)).toEqual([
      { ok: true, text: 'Agent 0.3.3' },
      { ok: true, note: true, text: 'The app is 0.4.0. Update the agent on the PC.' },
    ]);
    const same = await diagnose(client({ ...info, version: '0.4.0' }));
    expect(same.some((c) => c.note)).toBe(false);
  } finally {
    if (config) config.version = saved;
  }
});

// R-264: an agent that knows of updates is asked; the app's own version says
// nothing about a release. Updates off ask nothing, a failed check says nothing.
test('an agent that knows of updates gets the note only for a newer release (R-264)', async () => {
  const config = Constants.expoConfig as { version?: string } | null;
  const saved = config?.version;
  const run = async (on: boolean, answer: () => Promise<unknown>) => {
    const updateStatus = jest.fn(answer);
    const info = { ...base, version: '0.7.0', update: { on, can: on, allowed: true } } as Info;
    const checks = await diagnose({ info: async () => info, updateStatus } as unknown as AgentClient);
    return { notes: checks.filter((c) => c.note).map((c) => c.text), asked: updateStatus.mock.calls.length };
  };
  try {
    if (config) config.version = '0.7.1';
    expect(await run(true, async () => ({ newer: false, latest: '0.7.0' }))).toEqual({ notes: [], asked: 1 });
    expect(await run(true, async () => ({ newer: true, latest: '0.7.2' }))).toEqual({ notes: ['A newer agent (0.7.2) is out. Update it.'], asked: 1 });
    expect(await run(true, async () => ({ newer: false, checkError: 'unreachable' }))).toEqual({ notes: [], asked: 1 });
    expect(await run(true, () => Promise.reject(new Error('offline')))).toEqual({ notes: [], asked: 1 });
    expect(await run(false, async () => ({ newer: true, latest: '0.7.2' }))).toEqual({ notes: [], asked: 0 });
  } finally {
    if (config) config.version = saved;
  }
});

// R-264: a PC slow to ask GitHub does not hold up the other checks.
test('the check goes on when the PC takes long to look for a release (R-264)', async () => {
  jest.useFakeTimers();
  try {
    const info = { ...base, update: { on: true, can: true, allowed: true } } as Info;
    const updateStatus = (signal: AbortSignal) => new Promise((_, no) => signal.addEventListener('abort', () => no(new Error('stopped'))));
    const got = diagnose({ info: async () => info, updateStatus } as unknown as AgentClient);
    await jest.advanceTimersByTimeAsync(5000);
    expect((await got).map((c) => c.text)).toContain('Agent 0.3.3');
  } finally {
    jest.useRealTimers();
  }
});

// R-253 (#59, decision S): a PC whose Askorus icon runs says desktop.tray,
// and the check sends the person to its setup window instead of a
// terminal. Antigravity keeps the terminal: the window does not sign it in.
// An agent that leaves desktop out (older, or no icon) keeps the terminal.
test('a PC whose Askorus icon runs says to use its setup window (#59)', async () => {
  const at = '2026-11-27T03:02:52Z';
  const agents = [
    { agent: 'claude', version: '2.1.325', available: true, capabilities: ['list', 'ask'], notices: ['claude_login_expiring'], loginExpiresAt: at },
    { agent: 'codex', version: '0.167.1', available: true, capabilities: ['ask'], notices: ['codex_signed_out'] },
    { agent: 'opencode', available: false, capabilities: [], notices: ['opencode_not_found'] },
    { agent: 'agy', version: '1.0.0', available: true, capabilities: ['ask'], notices: ['agy_signed_out'] },
  ];
  const day = new Date(at).toLocaleDateString();
  const tray = await diagnose(client({ ...base, agents, desktop: { tray: true } } as Info));
  expect(tray.filter((c) => c.ai).map((c) => c.text)).toEqual([
    `Claude Code's sign-in on the PC ends on ${day}. Before then, open setup from the Askorus icon on the PC and sign in again.`,
    "Codex on the PC isn't signed in, so it can't answer. Open setup from the Askorus icon on the PC and sign in to Codex.",
    'OpenCode: not on this PC (left out of asks). To use it, open setup from the Askorus icon on the PC, install the OpenCode CLI, and sign in.',
    "Antigravity on the PC isn't signed in, so it can't answer. Run agy in a terminal on the PC and sign in with Google.",
  ]);
  for (const desktop of [undefined, { tray: false }]) {
    const old = await diagnose(client({ ...base, agents, desktop } as Info));
    expect(old.filter((c) => c.ai).map((c) => c.text)).toEqual([
      `Claude Code's sign-in on the PC ends on ${day}. Before then, run claude auth login in a terminal on the PC.`,
      "Codex on the PC isn't signed in, so it can't answer. Run codex login in a terminal on the PC.",
      'OpenCode: not on this PC (left out of asks). To use it, install the OpenCode CLI on the PC and sign in.',
      "Antigravity on the PC isn't signed in, so it can't answer. Run agy in a terminal on the PC and sign in with Google.",
    ]);
  }
  const missing = await diagnose(client({ ...base, agents: [{ agent: 'claude', available: false, capabilities: ['list'], notices: ['claude_not_found'] }], desktop: { tray: true } } as Info));
  expect(missing.find((c) => !c.ok)?.text).toBe("Claude Code wasn't found on the PC. To use My PCs, open setup from the Askorus icon on the PC, install Claude Code, and sign in.");
  setLang('ko');
  const ko = await diagnose(client({ ...base, agents: agents.slice(1, 2), desktop: { tray: true } } as Info));
  expect(ko.find((c) => !c.ok)?.text).toBe('PC의 Codex에 로그인되어 있지 않아 답하지 못합니다. PC의 Askorus 아이콘에서 설정 도우미를 열어 Codex에 로그인하세요.');
});
