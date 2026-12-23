// Connection checks for one PC, in the order things break: can the phone
// reach the PC, does the PC still know this phone, is Claude Code there.

import { agentBehind, appVersion } from '../api/agentUpdate';
import { agentName, noticeIsNote, noticeText, onTray, signInNotice, trayKey } from '../api/agents';
import type { AgentClient } from '../api/client';
import { errorText, type MessageKey, t } from '../i18n';
import { cause, causesToCheck } from './reach';

const checkKey: Record<string, MessageKey> = {
  phone_offline: 'reach.check.phone',
  pc_unreachable: 'reach.check.pc',
  not_own_pc: 'reach.check.not_own',
  pc_not_found: 'reach.check.not_found',
};

/**
 * note: nothing is wrong, but something is missing (an optional AI).
 * ai: the line is about installing or signing in to an AI, so the sheet
 * offers the README's guide (#60).
 */
export type Check = { ok: boolean; text: string; note?: boolean; ai?: boolean };

// Claude Code runs the remote sessions; the other AIs only answer
// questions for now (Phase 2), so a missing one is a note, not a failure.

// The API version this app speaks; a PC on an older one may lack features.
const apiVersion = 1;

// How long the check waits for the PC to ask GitHub; it mostly remembers.
const latestWaitMs = 5000;

/** The newer release the agent knows of; null when there is none, or the check failed or took too long. */
async function newerRelease(client: AgentClient): Promise<string | null> {
  const ac = new AbortController();
  const timer = setTimeout(() => ac.abort(), latestWaitMs);
  try {
    const st = await client.updateStatus(ac.signal);
    return (st.newer && st.latest) || null;
  } catch {
    return null;
  } finally {
    clearTimeout(timer);
  }
}

export async function diagnose(client: AgentClient): Promise<Check[]> {
  let info;
  try {
    info = await client.info(undefined, { fresh: true });
  } catch (e) {
    const c = cause(e);
    if (c === 'phone_offline' || c === 'pc_unreachable' || c === 'not_own_pc' || c === 'pc_not_found') {
      return [
        { ok: false, text: t(c === 'not_own_pc' ? 'reach.not_own_pc' : c === 'pc_not_found' ? 'reach.pc_not_found' : 'reach.offline') },
        ...causesToCheck(c).map((x) => ({ ok: false, text: t(checkKey[x]) })),
      ];
    }
    if (c === 'tailnet_login') return [{ ok: false, text: errorText(e) }];
    if (c === 'unpaired' || c === 'wrong_account') {
      return [
        { ok: true, text: t('diag.reached') },
        { ok: false, text: errorText(e) },
      ];
    }
    return [{ ok: false, text: errorText(e) }];
  }

  const out: Check[] = [
    { ok: true, text: t('diag.reached') },
    { ok: true, text: t('diag.paired') },
    info.apiVersion >= apiVersion
      ? { ok: true, text: t('diag.agent', { version: info.version }) }
      : { ok: false, text: t('diag.agentOld', { version: info.version }) },
  ];
  // A newer agent is out (as in ui/AgentUpdate, R-264): this one still
  // works, but the new features wait for it. An agent from before updates
  // is compared with this app.
  const app = appVersion();
  if (info.update) {
    const latest = info.update.on ? await newerRelease(client) : null;
    if (latest) out.push({ ok: true, note: true, text: t('diag.agentNewer', { want: latest }) });
  } else if (agentBehind(info.version, app)) out.push({ ok: true, note: true, text: t('diag.agentBehind', { want: app }) });
  // A PC whose Askorus icon runs: its setup window installs and signs in (#59).
  const tray = onTray(info);
  for (const a of info.agents) {
    const name = agentName(a.agent);
    if (a.agent === 'claude') {
      out.push(
        a.available
          ? { ok: true, text: t('diag.claude', { version: a.version ?? '?' }) }
          : { ok: false, ai: true, text: noticeText('claude_not_found', a, tray) },
      );
    } else if (a.available) {
      out.push({ ok: true, text: t('diag.askAgent', { name, version: a.version ?? '?' }) });
    } else {
      // Not installed, or there but not working (only an npm script, or
      // its version check failed): a note either way, with the reason.
      const notices = a.notices ?? [];
      const missing = notices.every((n) => n === `${a.agent}_not_found`);
      const say = missing ? trayKey('diag.askAgentMissing', tray) : 'diag.askAgentBroken';
      out.push({ ok: true, note: true, ai: true, text: t(say as MessageKey, { name }) });
      for (const n of missing ? [] : notices) {
        out.push({ ok: true, note: true, ai: true, text: noticeText(n, a, tray) });
      }
      continue;
    }
    // A signed-out AI is a failure; a sign-in that ends soon is a note (#60).
    for (const n of a.notices ?? []) {
      const ai = signInNotice(n);
      const text = noticeText(n, a, tray);
      out.push(noticeIsNote(n) ? { ok: true, note: true, ai, text } : { ok: false, ai, text });
    }
  }
  return out;
}
