import { useEffect, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { fail, QrButton, toast, useTitle } from '@/components/common';
import { Button } from '@/components/ui/button';
import { api } from '@/lib/api';
import { baseURL, can } from '@/lib/store';
import { card, pageHead } from '@/lib/styles';
import { transfer } from './send';

interface Device { id: string; name: string }
interface Key { id: string; secret: string }

export function DevicesPage({ guest = false }: { guest?: boolean }) {
  useTitle('Devices');
  const [key, setKey] = useState<Key>();
  const [pair, setPair] = useState('');
  const [busy, setBusy] = useState(false);
  const seen = useRef(new Set<string>());
  useEffect(() => {
    if (guest) setKey({ id: 'guest', secret: location.hash.slice(1) });
    else api<Key>('POST', '/api/devices').then(setKey).catch(fail);
  }, [guest]);
  const devices = useQuery({
    queryKey: ['devices', key?.id], enabled: !guest && !!key, refetchInterval: 4000,
    queryFn: () => api<Device[]>('GET', '/api/devices'),
  });
  const inbox = useQuery({
    queryKey: ['inbox', key?.secret], enabled: !!key, retry: false,
    refetchIntervalInBackground: true,
    refetchInterval: q => q.state.error ? false : 4000,
    queryFn: () => api<string[]>('POST', '/api/p/receive', undefined, { 'X-Device-Key': key!.secret }),
  });
  useEffect(() => {
    for (const token of inbox.data || []) {
      if (seen.current.has(token)) continue;
      seen.current.add(token);
      toast('New transfer received');
      if ('Notification' in window && Notification.permission === 'granted') {
        try { new Notification('New Tossr transfer'); } catch { /* in-page alert remains */ }
      }
    }
  }, [inbox.data]);

  async function send(id: string, files?: File[]) {
    setBusy(true);
    try {
      if (!files) {
        const text = await navigator.clipboard.readText();
        if (!text) throw new Error('Clipboard is empty');
        files = [new File([text], 'clipboard.txt', { type: 'text/plain' })];
      }
      const token = await transfer(files, 3600, true);
      await api('POST', '/api/devices/' + id, { token });
      toast('Sent');
    } catch (e) { fail(e); } finally { setBusy(false); }
  }
  const peers = devices.data?.filter(d => d.id !== key?.id) || [];
  return <div className={guest ? 'mx-auto max-w-xl p-8' : ''}>
    <div className={pageHead}><h1>{guest ? 'Receive files' : 'Devices'}</h1></div>
    <div className={card + ' grid gap-4 p-6'}>
      {!guest && key && <strong>This device · {key.id.slice(0, 5)}</strong>}
      <p>{inbox.error ? 'Connection lost or pairing expired. Reopen Devices or scan a new code.' : 'Keep this page open to receive files. Downloads work once.'}</p>
      {'Notification' in window && Notification.permission === 'default' && <Button onClick={() => Notification.requestPermission()}>Enable notifications</Button>}
      {!inbox.error && inbox.data?.map(token => <a className="underline" key={token} href={'/api/p/send/' + token}>Download transfer · {token.slice(0, 6)}</a>)}
      {!guest && can('upload') && can('share') && can('delete') && <>
        <Button onClick={async () => {
          try {
            const guestKey = await api<Key>('POST', '/api/devices?guest=1');
            setPair(baseURL() + '/receive#' + guestKey.secret);
          } catch (e) { fail(e); }
        }}>Pair a receiver for 10 minutes</Button>
        {pair && <div>Scan on the other device <QrButton url={pair} name="Pair device" /></div>}
        {!peers.length && <p>Open Devices on another signed-in browser or pair a receiver.</p>}
        {peers.map(d => <div key={d.id} className="flex flex-wrap items-center gap-3">
          <strong>{d.name} · {d.id.slice(0, 5)}</strong>
          <label className="cursor-pointer underline">Send files<input className="sr-only" type="file" multiple disabled={busy} onChange={e => {
            if (e.target.files?.length) void send(d.id, Array.from(e.target.files));
            e.target.value = '';
          }} /></label>
          <Button disabled={busy} onClick={() => send(d.id)}>Send clipboard text</Button>
        </div>)}
      </>}
    </div>
  </div>;
}
