// Display names of the AIs the agent may report. They are product names,
// the same in every language.

import { currentLang, has, t } from '../i18n';
import type { AdapterInfo, Info } from './types';

/** aiGuideUrl is the README's section on installing and signing in to the AI programs, in the app's language. */
export function aiGuideUrl(): string {
  return currentLang() === 'ko'
    ? 'https://github.com/heeo-dev/askorus/blob/main/README.ko.md#' + encodeURIComponent('ai-프로그램-설치')
    : 'https://github.com/heeo-dev/askorus#installing-the-ai-programs';
}

const names: Record<string, string> = { claude: 'Claude', codex: 'Codex', opencode: 'OpenCode', agy: 'Antigravity' };

/** supportedAIs are the AI programs the PC's agent can drive, in the order Manage AIs lists the missing ones (#20). */
export const supportedAIs = ['claude', 'codex', 'opencode', 'agy'] as const;

/** agentName is the name to show for an agent code; unknown codes show as they are. */
export function agentName(agent: string): string {
  return names[agent] ?? agent;
}

/** loginDay is the day an AI's sign-in ends, in the phone's own date form (#60). */
export function loginDay(iso?: string): string {
  const d = new Date(iso ?? '');
  return Number.isNaN(d.getTime()) ? (iso ?? '') : d.toLocaleDateString();
}

/**
 * noticeText turns one of an AI's notice codes into words; unknown codes
 * show as they are. A notice the PC gives a hint for has words of its own
 * (#62: Claude Code on a Mac whose agent was started over SSH).
 */
export function noticeText(code: string, a: Pick<AdapterInfo, 'loginExpiresAt' | 'signInHint'>, tray = false): string {
  const hinted = a.signInHint ? `notice.${code}_${a.signInHint}` : '';
  const key = hinted && has(hinted) ? hinted : trayKey(`notice.${code}`, tray);
  return has(key) ? t(key, { date: loginDay(a.loginExpiresAt) }) : code;
}

/**
 * onTray: the PC's Askorus icon runs, with its setup window (#59, decision
 * S). An older agent never says so, and the phone keeps the terminal words.
 */
export function onTray(info?: Pick<Info, 'desktop'> | null): boolean {
  return info?.desktop?.tray === true;
}

/**
 * trayKey is key's words for a PC whose Askorus icon runs (`<key>_tray`:
 * the setup window instead of a terminal) when tray and the app has them,
 * else key. Antigravity's sign-in has none: the window does not start it.
 */
export function trayKey(key: string, tray: boolean): string {
  const k = `${key}_tray`;
  return tray && has(k) ? k : key;
}

/** noticeIsNote: a notice that warns ahead (a sign-in that ends soon), not one that says the AI is broken. */
export function noticeIsNote(code: string): boolean {
  return code.endsWith('_login_expiring');
}

/** signInNotice: a notice about the AI's sign-in (#60). */
export function signInNotice(code: string): boolean {
  return code.endsWith('_signed_out') || code.endsWith('_login_expiring');
}

/**
 * signInNote is the line the AI picker shows under an AI whose sign-in
 * needs the person (#60): the connection check's words, and ends whether it
 * only ends soon (a heads-up) rather than being signed out already.
 */
export function signInNote(a: AdapterInfo | undefined, tray = false): { text: string; ends: boolean } | undefined {
  const code = a?.notices?.find(signInNotice);
  return a && code ? { text: noticeText(code, a, tray), ends: noticeIsNote(code) } : undefined;
}
