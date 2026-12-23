// R-264: the app and the agent of one version come out at different times
// (the app's test tracks, GitHub). An agent that knows of updates gets the
// notice only when it says a newer release is there, not because the app is
// newer; what was put away never hides a later release.

import { act, userEvent, within } from '@testing-library/react-native';
import Constants from 'expo-constants';
import { renderRouter, screen, waitFor } from 'expo-router/testing-library';

import { resetAgentUpdate } from '@/api/agentUpdate';
import { followTiming } from '@/api/selfUpdate';
import { ConnectionStore } from '@/connections/store';
import { FakeAgent, HOST, PORT, TOKEN } from '@/test/fakeAgent';

const appDir = './src/app';
const config = Constants.expoConfig as { version?: string } | null;
const saved = config?.version;
const savedEvery = followTiming.every;
let agent: FakeAgent;

beforeEach(async () => {
  if (config) config.version = '0.7.1';
  followTiming.every = 5;
  agent = new FakeAgent();
  agent.enableAsk();
  agent.version = '0.7.0';
  agent.enableUpdate('0.7.0');
  globalThis.fetch = agent.fetch;
  await new ConnectionStore().add({ kind: 'pc', name: 'DESKTOP-TEST', host: HOST, port: PORT, deviceId: 'dev-1', deviceName: 'Test Phone', pairedAt: 'x' }, TOKEN);
});

afterEach(() => {
  if (config) config.version = saved;
  followTiming.every = savedEvery;
});

const open = (url = '/') => renderRouter(appDir, { initialUrl: url });

/** The app opens again, with what was put away read back from the phone. */
async function reopen(r: Awaited<ReturnType<typeof open>>) {
  await r.unmount();
  resetAgentUpdate();
  agent.updateCalls = [];
  return open();
}

/** Lets the answers arrive (renderRouter uses fake timers), then: no notice. */
async function noNotice() {
  await act(async () => {
    await jest.advanceTimersByTimeAsync(500);
  });
  expect(screen.queryByTestId('agent-update-band')).toBeNull();
  expect(screen.queryByTestId('agent-update')).toBeNull();
}

test('an app newer than the agent shows nothing while no newer agent is out, then the real one', async () => {
  const r = await open();
  await waitFor(() => expect(agent.updateCalls).toEqual(['GET']));
  await noNotice();

  agent.updateLatest = '0.7.1';
  await reopen(r);
  expect(await screen.findByText('New PC agent 0.7.1')).toBeTruthy();
});

test('My PCs shows no card either', async () => {
  await open('/pcs');
  await waitFor(() => expect(agent.updateCalls).toContain('GET'));
  await noNotice();
});

test('an app of the version before takes the newer agent, and then shows nothing', async () => {
  if (config) config.version = '0.7.0';
  agent.updateLatest = '0.7.1';
  const user = userEvent.setup();
  const r = await open();
  const band = within(await screen.findByTestId('agent-update-band'));
  await user.press(band.getByRole('button', { name: 'Update now' }));
  const sheet = within(await screen.findByTestId('agent-update-sheet'));
  await user.press(await sheet.findByRole('button', { name: 'Update now' }));
  expect(await sheet.findByText('The agent is now 0.7.1.')).toBeTruthy();

  await reopen(r);
  await waitFor(() => expect(agent.updateCalls).toEqual(['GET']));
  await noNotice();
});

test('Later hides that release only: the next one shows, also one older than the app', async () => {
  if (config) config.version = '0.8.0';
  agent.updateLatest = '0.7.1';
  const user = userEvent.setup();
  let r = await open();
  await user.press(await screen.findByRole('button', { name: 'Later' }));
  await noNotice();

  r = await reopen(r);
  await waitFor(() => expect(agent.updateCalls).toEqual(['GET']));
  await noNotice();

  agent.updateLatest = '0.7.2';
  await reopen(r);
  expect(await screen.findByText('New PC agent 0.7.2')).toBeTruthy();
});

test('updates off: nothing is asked and nothing shows', async () => {
  agent.update = { on: false, can: false, why: 'off', allowed: true };
  agent.updateLatest = '0.7.1';
  await open();
  expect(await screen.findByLabelText('Ask a question')).toBeTruthy();
  await noNotice();
  expect(agent.updateCalls).toEqual([]);
});

test('a check that failed shows nothing', async () => {
  agent.updateLatest = '0.7.1';
  agent.updateCheckError = 'unreachable';
  await open();
  await waitFor(() => expect(agent.updateCalls).toEqual(['GET']));
  await noNotice();
});

test('an agent from before updates is still compared with the app', async () => {
  agent.version = '0.4.0';
  agent.update = undefined;
  await open();
  expect(await screen.findByText('New PC agent 0.7.1')).toBeTruthy();
  expect(screen.getByRole('button', { name: 'How to update' })).toBeTruthy();
  expect(agent.updateCalls).toEqual([]);
});
