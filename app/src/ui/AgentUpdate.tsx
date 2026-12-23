// The notice that a newer agent is out for the PC. An agent that knows of
// updates (0.5.0 on, #35) is asked, and the notice shows only when it says
// there is a newer release: the app reaches the store's test tracks at
// other times than the agent reaches GitHub, so an app newer than the agent
// says nothing about a release (R-264). Updates off or a check that failed
// show no notice; Settings' PC sheet says why. An agent from before that
// is compared with this app's version (11-18). An agent that can update
// itself gets 업데이트, which opens the update panel in a sheet; an older one
// gets the line to run on the PC, with a copy and a send button, since the
// line is typed on the PC and not on this phone. Put away, it stays away for
// these two versions on this PC.
//
// Two looks: the card (My PCs) and the band (#67), one line under the top
// bar of the ask screen, where the app opens, with 지금 올리기 and × (나중에).
// Once an update from the sheet has ended at the version wanted, the notice
// goes at once (#66: it stayed until the screen asked the PC again), and
// onUpdated tells the screen to ask the PC again when the sheet closes.

import * as Clipboard from 'expo-clipboard';
import { useEffect, useState } from 'react';
import { Platform, Share, type StyleProp, StyleSheet, Text, View, type ViewStyle } from 'react-native';

import { agentBehind, appVersion, updateLine, useAgentUpdate } from '@/api/agentUpdate';
import type { AgentClient } from '@/api/client';
import type { UpdateInfo } from '@/api/types';
import { t } from '@/i18n';

import { Button } from './Button';
import { Icon, IconButton } from './Icon';
import { Sheet } from './Sheet';
import { themed, useTheme } from './theme';
import { UpdatePanel } from './UpdatePanel';

const mono = Platform.select({ ios: 'Menlo', default: 'monospace' });

export function AgentUpdate({
  pcId,
  version,
  os,
  update,
  client,
  deviceId,
  variant = 'card',
  onUpdated,
  style,
}: {
  pcId: string | null | undefined;
  version: string | undefined;
  os: string | undefined;
  /** /v1/info's update (#35); an older agent has none. */
  update?: UpdateInfo;
  client?: AgentClient | null;
  /** This phone's id on the PC. */
  deviceId?: string;
  /** 'band': one line for the top of the ask screen (#67); 'card' by default. */
  variant?: 'card' | 'band';
  /** Told when the sheet closes after an update ended, so the screen asks the PC for its version again (#66). */
  onUpdated?: () => void;
  style?: StyleProp<ViewStyle>;
}) {
  const th = useTheme();
  const s = styles(th);
  const app = appVersion();
  const [latest, setLatest] = useState<string | null>(null);
  useEffect(() => {
    setLatest(null);
    if (!client || !update?.on) return;
    const ac = new AbortController();
    client
      .updateStatus(ac.signal)
      .then((st) => st.newer && st.latest && setLatest(st.latest))
      .catch(() => undefined);
    return () => ac.abort();
  }, [client, update?.on, version]);
  // The version to update to: '' while no newer release is known.
  const target = update ? (update.on && latest) || '' : app;
  const { show, putAway } = useAgentUpdate(pcId, version, target);
  const [open, setOpen] = useState(false);
  const [copied, setCopied] = useState(false);
  // An update from the sheet ended (#66): the version it reached, and whether any ended.
  const [reached, setReached] = useState<string | null>(null);
  const [ended, setEnded] = useState(false);
  useEffect(() => {
    setReached(null);
    setEnded(false);
  }, [pcId, version]);
  const done = !!reached && !agentBehind(reached, target);
  if ((!show || !version || done) && !open) return null;
  const self = !!update?.can && !!update.allowed && !!client;
  const { shell, line } = updateLine(os ?? '');
  const copy = async () => {
    await Clipboard.setStringAsync(line);
    setCopied(true);
  };
  const close = () => {
    setOpen(false);
    if (ended) onUpdated?.();
  };
  const notice =
    show && version && !done ? (
      variant === 'band' ? (
        <View style={[s.band, style]} testID="agent-update-band">
          <Icon name="send" size={20} color={th.mark} />
          <Text style={s.bandText} numberOfLines={2}>
            {t('agentUpdate.band', { want: target })}
          </Text>
          <Button label={t(self ? 'agentUpdate.now' : 'agentUpdate.how')} onPress={() => setOpen(true)} style={s.bandButton} />
          <IconButton name="close" label={t('agentUpdate.later')} onPress={putAway} size={18} color={th.caption} />
        </View>
      ) : (
        <View style={[s.card, style]} testID="agent-update">
          <Text style={s.title} accessibilityRole="header">
            {t('agentUpdate.title')}
          </Text>
          <Text style={s.body}>{t(target === app ? 'agentUpdate.body' : 'agentUpdate.bodyLatest', { have: version, want: target })}</Text>
          <View style={s.buttons}>
            <Button variant="outline" label={t(self ? 'agentUpdate.now' : 'agentUpdate.how')} onPress={() => setOpen(true)} />
            <Button variant="quiet" label={t('agentUpdate.later')} onPress={putAway} />
          </View>
        </View>
      )
    ) : null;
  return (
    <>
      {notice}
      <Sheet open={open} onClose={close} title={t('agentUpdate.title')} testID="agent-update-sheet">
        {self ? (
          <View style={s.sheetBody}>
            <UpdatePanel
              client={client ?? null}
              deviceId={deviceId ?? ''}
              onEnded={(o) => {
                setEnded(true);
                if (o.kind === 'done') setReached(o.version);
              }}
            />
          </View>
        ) : (
          <View style={s.sheetBody}>
            <Text style={s.intro}>{t(shell === 'powershell' ? 'agentUpdate.runWindows' : 'agentUpdate.runUnix')}</Text>
            <View style={s.code}>
              <Text style={s.codeText} selectable>
                {line}
              </Text>
              <IconButton name={copied ? 'check' : 'copy'} label={t('sheet.copy')} onPress={copy} size={20} color={copied ? th.ok : th.textSub} />
            </View>
            {copied ? <Text style={s.caption}>{t('sheet.copied')}</Text> : null}
            <Text style={s.caption}>{t('agentUpdate.keeps')}</Text>
            <Button variant="outline" icon="share" label={t('agentUpdate.send')} onPress={() => Share.share({ message: line }).catch(() => undefined)} />
          </View>
        )}
      </Sheet>
    </>
  );
}

const styles = themed((th) =>
  StyleSheet.create({
    card: { gap: 8, padding: 16, borderRadius: 16, borderWidth: 1, borderColor: th.softLine, backgroundColor: th.soft },
    band: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: 10,
      marginHorizontal: 16,
      marginTop: 4,
      marginBottom: 4,
      paddingVertical: 4,
      paddingLeft: 14,
      paddingRight: 2,
      borderRadius: 14,
      borderWidth: 1,
      borderColor: th.softLine,
      backgroundColor: th.soft,
    },
    bandText: { flex: 1, minWidth: 0, fontSize: 15, lineHeight: 20, color: th.text },
    bandButton: { minHeight: 38, borderRadius: 19, paddingHorizontal: 14 },
    title: { fontSize: 15, fontWeight: '600', lineHeight: 21, color: th.text },
    body: { fontSize: 14, lineHeight: 20.3, color: th.textSub },
    buttons: { flexDirection: 'row', flexWrap: 'wrap', alignItems: 'center', gap: 8, marginTop: 4 },
    sheetBody: { gap: 14, paddingTop: 6, paddingHorizontal: 20, paddingBottom: 8 },
    intro: { fontSize: 15, lineHeight: 23, color: th.textSub },
    code: { flexDirection: 'row', alignItems: 'center', gap: 8, paddingVertical: 10, paddingLeft: 14, paddingRight: 4, borderRadius: 14, backgroundColor: th.raised },
    codeText: { flex: 1, minWidth: 0, fontFamily: mono, fontSize: 13, lineHeight: 19, color: th.text },
    caption: { fontSize: 13, lineHeight: 19.5, color: th.caption },
  }),
);
