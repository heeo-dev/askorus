// An agent on the PC that a newer one is out for. An agent from before
// updates (#35, 0.5.0) cannot say so itself: its version is compared with
// this app's (11-18), and any app that does this has a newer agent waiting
// on the releases page. An agent since then is asked for the latest release
// instead (ui/AgentUpdate, R-264). The phone asks nothing of the internet
// for this (N1).
//
// The notice can be put away for one PC; it comes back when the agent's
// version or the one to update to changes.

import Constants from 'expo-constants';
import { useEffect, useSyncExternalStore } from 'react';

import { type KeyValue, secureKeyValue } from '@/connections/store';

export type Version = readonly [number, number, number];

/** parseVersion reads major.minor.patch at the start ('0.4.0-dev+f0a576d' is 0.4.0); null when there is none. */
export function parseVersion(v: string | null | undefined): Version | null {
  const m = /^v?(\d+)\.(\d+)\.(\d+)/.exec((v ?? '').trim());
  return m ? [Number(m[1]), Number(m[2]), Number(m[3])] : null;
}

function before(a: Version, b: Version): boolean {
  for (let i = 0; i < 3; i++) if (a[i] !== b[i]) return a[i] < b[i];
  return false;
}

/**
 * agentBehind: the agent's version is older than the app's. False when either
 * is not a version (a build run by hand, tests) and when the agent is newer.
 */
export function agentBehind(agent: string | null | undefined, app: string | null | undefined): boolean {
  const a = parseVersion(agent);
  const b = parseVersion(app);
  return !!a && !!b && before(a, b);
}

/** This app's version (app.json's); '' under tests. */
export function appVersion(): string {
  return Constants.expoConfig?.version ?? '';
}

/** The one line that installs the agent, or updates it when run again (#37, #52). */
export const installLine = {
  windows: 'irm https://github.com/heeo-dev/askorus/releases/latest/download/install.ps1 | iex',
  unix: 'curl -fsSL https://github.com/heeo-dev/askorus/releases/latest/download/install.sh | sh',
} as const;

/** The line for the PC's system, and where it is typed. */
export function updateLine(os: string): { shell: 'powershell' | 'terminal'; line: string } {
  return os === 'windows' ? { shell: 'powershell', line: installLine.windows } : { shell: 'terminal', line: installLine.unix };
}

// The notices put away: PC id → 'agent>target' of the versions it was about.
const key = 'agentUpdate.v1';
let away: Record<string, string> | null = null;
let reading: Promise<void> | null = null;
let store: KeyValue = secureKeyValue;
const subs = new Set<() => void>();

function emit() {
  for (const fn of [...subs]) fn();
}

function subscribe(fn: () => void) {
  subs.add(fn);
  return () => {
    subs.delete(fn);
  };
}

function read(): Promise<void> {
  reading ??= (async () => {
    let got: Record<string, string> = {};
    try {
      const raw = await store.get(key);
      const v: unknown = raw ? JSON.parse(raw) : {};
      if (v && typeof v === 'object' && !Array.isArray(v)) {
        got = Object.fromEntries(Object.entries(v).filter((e): e is [string, string] => typeof e[1] === 'string'));
      }
    } catch {
      // A store that cannot be read shows the notice again; nothing is lost.
    }
    away = got;
    emit();
  })();
  return reading;
}

const pair = (agent: string, target: string) => `${agent}>${target}`;

/**
 * useAgentUpdate: whether to show the notice for this PC, and how to put it
 * away. target is the version to update to, '' when none is known. Nothing shows until the store was read, so a notice put away does not
 * flash on opening the app.
 */
export function useAgentUpdate(pcId: string | null | undefined, agent: string | null | undefined, target: string): { show: boolean; putAway: () => void } {
  const put = useSyncExternalStore(subscribe, () => away);
  useEffect(() => {
    if (!away) read().catch(() => undefined);
  }, []);
  const behind = !!pcId && agentBehind(agent, target);
  const show = behind && put !== null && put[pcId ?? ''] !== pair(agent ?? '', target);
  const putAway = () => {
    if (!pcId || !agent) return;
    away = { ...(away ?? {}), [pcId]: pair(agent, target) };
    emit();
    store.set(key, JSON.stringify(away)).catch(() => undefined);
  };
  return { show, putAway };
}

/** For tests: forget what was read, and read from kv from now on. */
export function resetAgentUpdate(kv: KeyValue = secureKeyValue) {
  away = null;
  reading = null;
  store = kv;
}
