// The words for an AI's notices on a PC whose Askorus icon runs (#59, decision S).

import type { AdapterInfo, Info } from './types';
import { setLang } from '../i18n';
import { noticeText, onTray, signInNote, trayKey } from './agents';

afterEach(() => setLang('en'));

// R-253: desktop.tray picks the setup window's words; an older agent (no
// desktop), tray false, or a key without tray words keeps the usual ones.
test('desktop.tray picks the setup window words, its absence the terminal ones', () => {
  expect(onTray({ desktop: { tray: true } } as Info)).toBe(true);
  expect(onTray({ desktop: { tray: false } } as Info)).toBe(false);
  expect(onTray({} as Info)).toBe(false);
  expect(onTray(null)).toBe(false);
  expect(onTray(undefined)).toBe(false);
  expect(trayKey('ais.noteAdd', true)).toBe('ais.noteAdd_tray');
  expect(trayKey('ais.noteAdd', false)).toBe('ais.noteAdd');
  expect(trayKey('notice.agy_signed_out', true)).toBe('notice.agy_signed_out');

  const claude = { agent: 'claude', available: true, capabilities: ['list', 'ask'], notices: ['claude_signed_out'] } as unknown as AdapterInfo;
  expect(noticeText('claude_signed_out', claude, true)).toBe(
    "Claude Code on the PC isn't signed in, so it can't answer. Open setup from the Askorus icon on the PC and sign in to Claude Code.",
  );
  expect(noticeText('claude_signed_out', claude)).toBe("Claude Code on the PC isn't signed in, so it can't answer. Run claude auth login in a terminal on the PC.");
  expect(signInNote(claude, true)?.text).toContain('Open setup from the Askorus icon');
  expect(signInNote(claude)?.text).toContain('claude auth login');
  // A notice the app has no words for shows as it is, tray or not.
  expect(noticeText('claude_something_new', claude, true)).toBe('claude_something_new');

  setLang('ko');
  expect(noticeText('opencode_signed_out', claude, true)).toBe(
    'PC의 OpenCode가 쓰는 모델에 로그인되어 있지 않아 답하지 못합니다. PC의 Askorus 아이콘에서 설정 도우미를 열어 OpenCode에 로그인하고 모델의 공급자(기본은 OpenCode Go)를 고르세요.',
  );
});
