// R-266 (#102): what the Ask screen and My PCs say of a PC follows what happened
// while another screen was in front. The tabs stay mounted, so nothing here
// opens the app again: the PC dropped this phone and was paired again, or
// its agent was updated from somewhere else.

import { act, userEvent, within } from '@testing-library/react-native';
import Constants from 'expo-constants';
import { router } from 'expo-router';
import { renderRouter, screen, waitFor } from 'expo-router/testing-library';
import { AppState } from 'react-native';

import { followTiming } from '@/api/selfUpdate';
import { defaultAskPrefs, saveAskPrefs } from '@/ask/prefs';
import { ConnectionStore } from '@/connections/store';
import { DEBATE_AFTER, FakeAgent, HOST, PORT, session, TOKEN } from '@/test/fakeAgent';
import { mockTailnet } from '@/test/tailnet';
import { usageEveryMs } from '@/ui/shell/pcUsage';

const appDir = './src/app';
const otherHost = 'laptop-test.tail0.ts.net';
const dropped = 'This phone is no longer paired with the PC';
const config = Constants.expoConfig as { version?: string } | null;
const savedVersion = config?.version;
const savedEvery = followTiming.every;
// Jest's stand-in is no state at all.
const appState = AppState as { currentState: unknown };
const savedState = appState.currentState;
type User = ReturnType<typeof userEvent.setup>;

let agent: FakeAgent;
let other: FakeAgent;

beforeEach(() => {
  if (config) config.version = '0.7.1';
  followTiming.every = 5;
  appState.currentState = 'active'; // the app is in front: the 5-minute look at the plans goes on
  agent = new FakeAgent();
  agent.enableAsk();
  other = new FakeAgent();
  other.enableAsk();
  globalThis.fetch = (async (u: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(String(u));
    return url.hostname === otherHost ? other.fetch(`http://${HOST}:${PORT}${url.pathname}${url.search}`, init) : agent.fetch(u, init);
  }) as typeof fetch;
  mockTailnet.devices = [{ name: HOST, host: 'askorus-desktop-test', online: true, os: 'windows' }];
});

afterEach(() => {
  if (config) config.version = savedVersion;
  followTiming.every = savedEvery;
  appState.currentState = savedState;
});

const paired = (name = 'DESKTOP-TEST', host = HOST) =>
  new ConnectionStore().add({ kind: 'pc', name, host, port: PORT, deviceId: 'dev-1', deviceName: 'Test Phone', pairedAt: 'x' }, TOKEN);

const pass = (ms = 500) => act(async () => void (await jest.advanceTimersByTimeAsync(ms)));
const toAsk = (user: User) => user.press(screen.getByRole('tab', { name: 'All at once' }));
const infos = (a: FakeAgent) => a.callsTo('GET', '/v1/info').length;

async function ask(user: User, question: string, label = 'Ask a question', button = 'Ask') {
  await user.type(await screen.findByLabelText(label), question);
  await user.press(screen.getByRole('button', { name: button }));
}

/** On the pairing screen: the PC found in the account, allowed on the PC, back to My PCs. */
async function pairAgain(user: User) {
  await user.press(within(await screen.findByTestId('found-pcs')).getByRole('button', { name: /^DESKTOP-TEST/ }));
  await user.press(await screen.findByRole('button', { name: 'Pair' }));
  await user.press(await screen.findByRole('button', { name: 'Done' }));
}

describe('paired again after the PC dropped this phone', () => {
  test('the card goes, and a question can be asked', async () => {
    await paired();
    agent.revoke();
    const user = userEvent.setup();
    await renderRouter(appDir, { initialUrl: '/' });
    expect(await screen.findByText(dropped)).toBeTruthy();

    await user.press(screen.getByRole('button', { name: 'Pair again' }));
    await pairAgain(user);
    expect(await screen.findByText('Connected · agent 0.1.0')).toBeTruthy();
    const before = agent.calls.length;
    await toAsk(user);
    expect(await screen.findByLabelText('Ask a question')).toBeTruthy();
    expect(screen.queryByText(dropped)).toBeNull();
    await ask(user, 'hello again');
    expect(await screen.findByText('opencode says: hello again')).toBeTruthy();
    // The dead token is not sent once more: the PC counts each as a failed attempt (R-115).
    expect(agent.calls.slice(before).filter((c) => c.auth === `Bearer ${TOKEN}`)).toEqual([]);
  });

  test('My PCs, open before, connects again too', async () => {
    agent.sessions = [session({ id: 'claude:1', title: 'Fix the login bug', state: 'running' })];
    await paired();
    const user = userEvent.setup();
    await renderRouter(appDir, { initialUrl: '/' });
    await screen.findByLabelText('Ask a question');
    await user.press(screen.getByRole('tab', { name: /^My PC/ }));
    expect(await screen.findByText('Fix the login bug')).toBeTruthy();

    agent.revoke();
    await toAsk(user);
    await user.press(screen.getByRole('tab', { name: /^My PC/ }));
    expect(await screen.findAllByText(dropped)).not.toHaveLength(0);
    await user.press(screen.getByRole('button', { name: 'Pair again' }));
    await within(await screen.findByTestId('found-pcs')).findByRole('button', { name: /^DESKTOP-TEST/ });
    const before = agent.calls.length;
    await pairAgain(user);
    expect(await screen.findByText('Fix the login bug')).toBeTruthy();
    expect(await screen.findByText('Connected · agent 0.1.0')).toBeTruthy();
    expect(screen.queryByText(dropped)).toBeNull();
    expect(agent.calls.slice(before).filter((c) => c.auth === `Bearer ${TOKEN}`)).toEqual([]);
  });

  test('an open conversation goes on, also when the screen had not noticed', async () => {
    await paired();
    const user = userEvent.setup();
    await renderRouter(appDir, { initialUrl: '/' });
    await ask(user, 'first');
    expect(await screen.findByText('opencode says: first')).toBeTruthy();

    agent.revoke();
    await act(async () => router.push('/pair'));
    await pairAgain(user);
    await toAsk(user);
    expect(await screen.findByText('opencode says: first')).toBeTruthy();
    await ask(user, 'second', 'Follow up', 'Send');
    expect(await screen.findByText('opencode says: second')).toBeTruthy();
    expect(screen.queryByText(dropped)).toBeNull();
  });

  test('a question cut off by it is taken up again', async () => {
    await paired();
    agent.runLimit = 1;
    const user = userEvent.setup();
    await renderRouter(appDir, { initialUrl: '/' });
    await ask(user, 'long one');
    await waitFor(() => expect(agent.runRequests()).toHaveLength(1));

    agent.revoke();
    await pass();
    await act(async () => router.push('/pair'));
    await pairAgain(user);
    agent.runLimit = Infinity;
    await toAsk(user);
    await user.press(await screen.findByRole('button', { name: 'Try again' }));
    expect(await screen.findByText('opencode says: long one')).toBeTruthy();
    expect(agent.runRequests()).toHaveLength(1); // the same run, not asked twice
  });

  test('with two PCs: the current one is read again, the other stays as it was', async () => {
    const desktop = await paired();
    await paired('LAPTOP-TEST', otherHost);
    await saveAskPrefs({ ...defaultAskPrefs, pc: desktop.id });
    agent.revoke();
    const user = userEvent.setup();
    await renderRouter(appDir, { initialUrl: '/' });
    expect(await screen.findByText(dropped)).toBeTruthy();
    await user.press(screen.getByRole('button', { name: 'Pair again' }));
    await pairAgain(user);
    await user.press(await screen.findByRole('button', { name: 'Close' })); // the PC picker (R-94)
    await toAsk(user);
    expect(await screen.findByLabelText('Ask a question')).toBeTruthy();
    expect(screen.queryByText(dropped)).toBeNull();
    await ask(user, 'which PC');
    expect(await screen.findByText('opencode says: which PC')).toBeTruthy();
    expect(agent.runRequests()).toHaveLength(1);
    expect(other.runRequests()).toHaveLength(0);
  });

  test('another PC paired again leaves the current one alone', async () => {
    await paired('LAPTOP-TEST', otherHost);
    await paired();
    const user = userEvent.setup();
    await renderRouter(appDir, { initialUrl: '/' });
    await ask(user, 'on the laptop');
    expect(await screen.findByText('opencode says: on the laptop')).toBeTruthy();
    agent.revoke();
    await act(async () => router.push('/pair'));
    await pairAgain(user);
    await user.press(await screen.findByRole('button', { name: 'Close' }));
    await pass();
    const before = infos(other);
    await toAsk(user);
    await pass();
    expect(screen.getByText('opencode says: on the laptop')).toBeTruthy();
    expect(infos(other)).toBe(before);
    await ask(user, 'and then', 'Follow up', 'Send');
    expect(await screen.findByText('opencode says: and then')).toBeTruthy();
    expect(other.runRequests()).toHaveLength(2);
  });
});

describe('the agent updated from somewhere else than the band', () => {
  const band = () => !!screen.queryByTestId('agent-update-band');

  beforeEach(() => {
    agent.version = '0.7.0';
    agent.enableUpdate('0.7.1');
  });

  async function openWithBand() {
    await paired();
    const user = userEvent.setup();
    await renderRouter(appDir, { initialUrl: '/' });
    expect(await screen.findByText('New PC agent 0.7.1')).toBeTruthy();
    return user;
  }

  async function updateFromSettings(user: User) {
    await act(async () => router.push('/settings'));
    await user.press(await screen.findByRole('button', { name: /^DESKTOP-TEST, / }));
    const sheet = within(await screen.findByTestId('pc-sheet'));
    await user.press(await sheet.findByRole('button', { name: 'Update now' }));
    return sheet;
  }

  test("updated in Settings' PC sheet: the band is gone on coming back, and coming back asks nothing", async () => {
    const user = await openWithBand();
    const sheet = await updateFromSettings(user);
    expect(await sheet.findByText('The agent is now 0.7.1.')).toBeTruthy();
    await pass();
    const before = infos(agent);
    await act(async () => router.back());
    await pass();
    expect(band()).toBe(false);
    for (let i = 0; i < 3; i++) {
      await act(async () => router.push('/about'));
      await act(async () => router.back());
      await pass();
    }
    expect(infos(agent)).toBe(before);
  });

  test("updated from My PCs' card: the band is gone too", async () => {
    const user = await openWithBand();
    await user.press(screen.getByRole('tab', { name: /^My PC/ }));
    await user.press(within(await screen.findByTestId('agent-update')).getByRole('button', { name: 'Update now' }));
    const sheet = within(await screen.findByTestId('agent-update-sheet'));
    await user.press(await sheet.findByRole('button', { name: 'Update now' }));
    expect(await sheet.findByText('The agent is now 0.7.1.')).toBeTruthy();
    await user.press(screen.getByRole('button', { name: 'Close' }));
    await toAsk(user);
    await pass();
    expect(band()).toBe(false);
  });

  test("the band's own sheet closed while the update still runs: the band goes once it is done", async () => {
    agent.updateWaits = 5;
    const user = await openWithBand();
    await user.press(within(screen.getByTestId('agent-update-band')).getByRole('button', { name: 'Update now' }));
    const sheet = within(await screen.findByTestId('agent-update-sheet'));
    await user.press(await sheet.findByRole('button', { name: 'Update now' }));
    await user.press(screen.getByRole('button', { name: 'Close' }));
    await pass();
    expect(agent.version).toBe('0.7.1');
    expect(band()).toBe(false);
    const calls = agent.updateCalls.length;
    await pass(5000);
    expect(agent.updateCalls).toHaveLength(calls); // followed to its end, not for ever
  });

  test('updated on the PC: gone with the next look at the plans, no request of its own', async () => {
    await openWithBand();
    agent.version = '0.7.1';
    await pass(usageEveryMs);
    expect(band()).toBe(false);
  });

  test('a conversation with a question on its way stays as it is', async () => {
    agent.runLimit = 1;
    const user = await openWithBand();
    await ask(user, 'long one');
    await waitFor(() => expect(agent.runRequests()).toHaveLength(1));
    const sheet = await updateFromSettings(user);
    expect(await sheet.findByText('The agent is now 0.7.1.')).toBeTruthy();
    await act(async () => router.back());
    agent.runLimit = Infinity;
    expect(await screen.findByText('opencode says: long one')).toBeTruthy();
    expect(band()).toBe(false);
    expect(agent.runRequests()).toHaveLength(1);
  });

  test('a running debate goes on, and the band goes', async () => {
    agent.enableSynth();
    agent.enableDebate();
    agent.debateReply = 'hold';
    await saveAskPrefs({ ...defaultAskPrefs, debateNoticed: true });
    const user = await openWithBand();
    await ask(user, 'When is the first ferry?');
    await user.press(await screen.findByRole('button', { name: 'Debate' }, { timeout: 5000 }));
    await waitFor(() => expect(agent.debateRequests()).toHaveLength(1));
    const sheet = await updateFromSettings(user);
    expect(await sheet.findByText('The agent is now 0.7.1.')).toBeTruthy();
    await act(async () => router.back());
    agent.releaseDebates();
    expect(await screen.findByText(DEBATE_AFTER, {}, { timeout: 8000 })).toBeTruthy();
    expect(band()).toBe(false);
    expect(agent.debateRequests()).toHaveLength(1);
  });

  test('put away with Later it stays away, whatever is read again', async () => {
    const user = await openWithBand();
    await user.press(screen.getByRole('button', { name: 'Later' }));
    await waitFor(() => expect(band()).toBe(false));
    await act(async () => router.push('/settings'));
    await user.press(await screen.findByRole('button', { name: /^DESKTOP-TEST, / }));
    expect(await within(await screen.findByTestId('pc-sheet')).findByText('Agent update')).toBeTruthy();
    await act(async () => router.back());
    await pass(usageEveryMs);
    expect(band()).toBe(false);
  });

  test('another PC updated leaves the band of the current one', async () => {
    other.version = '0.7.0';
    other.enableUpdate('0.7.1');
    await paired();
    await paired('LAPTOP-TEST', otherHost);
    const user = userEvent.setup();
    await renderRouter(appDir, { initialUrl: '/' });
    expect(await screen.findByText('New PC agent 0.7.1')).toBeTruthy();
    await act(async () => router.push('/settings'));
    await user.press(await screen.findByRole('button', { name: /^LAPTOP-TEST/ }));
    const sheet = within(await screen.findByTestId('pc-sheet'));
    await user.press(await sheet.findByRole('button', { name: 'Update now' }));
    expect(await sheet.findByText('The agent is now 0.7.1.')).toBeTruthy();
    await act(async () => router.back());
    await pass();
    expect(screen.getByText('New PC agent 0.7.1')).toBeTruthy();
  });
});
