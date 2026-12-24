import { tr } from '@/lib/language';
import { useQuery } from '@tanstack/react-query';
import { useState } from 'react';
import { Empty, fail, toast, useTitle } from '@/components/common';
import { confirmDialog } from '@/components/dialogs';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { api } from '@/lib/api';
import { fmtDate, plural } from '@/lib/format';
import { refresh } from '@/lib/query';
import { useAppState } from '@/lib/store';
import { card, pageHead } from '@/lib/styles';

interface Access {
  id: string;
  owner: string;
  name: string;
  token?: string;
  password: boolean;
  upload: boolean;
  expires: number;
  folder: boolean;
  files?: string[];
}

function Details({ link }: { link: Access }) {
  return <div className="text-sm text-fg-3">{[
    link.owner, link.folder ? 'Folder' : 'File', link.password && 'Password required',
    link.upload && 'Accepts uploads', link.expires ? 'Expires ' + fmtDate(link.expires) : 'No expiry',
  ].filter(Boolean).join(' · ')}</div>;
}

export function IncomingPage() {
  useTitle('Shared with me');
  const { user } = useAppState();
  const q = useQuery({ queryKey: ['incoming', user?.id], queryFn: () => api<Access[]>('GET', '/api/incoming'), staleTime: 0 });
  return <>
    <div className={pageHead}><h1>{tr('Shared with me')}</h1></div>
    <div className={card}>
      {q.error && <Empty title={q.error.message} />}
      {q.isPending && <p className="p-4">Loading…</p>}
      {q.data?.length === 0 && <Empty title="Nothing shared yet"><p>Files and folders shared with your account will appear here.</p></Empty>}
      {q.data?.map(link => <a key={link.id} href={'/s/' + link.token} className="block border-b p-4 last:border-0">
        <div className="break-all font-medium">{link.name}</div>
        <Details link={link} />
      </a>)}
    </div>
  </>;
}

const endpoint = '/api/admin/public-links';

export function PublicInventory() {
  const [busy, setBusy] = useState(false);
  const [search, setSearch] = useState('');
  const q = useQuery({ queryKey: ['public-links'], queryFn: () => api<{links: Access[]; drops: number}>('GET', endpoint), staleTime: 0 });
  async function revoke() {
    if (!await confirmDialog('Revoke all public links?', 'Permanently remove every public share, including password-protected and expired links, and disable all upload drops. Account-only links and stored files will remain.', {label: 'Revoke all'})) return;
    setBusy(true);
    try {
      const result = await api<{shares: number; drops: number}>('DELETE', endpoint);
      toast(`Removed ${plural(result.shares, 'link')} and disabled ${plural(result.drops, 'drop')}`);
      refresh(['public-links'], ['shares'], ['drops'], ['activity']);
    } catch (e) { fail(e); } finally { setBusy(false); }
  }
  const term = search.trim().toLowerCase();
  const links = q.data?.links.filter(l => [l.owner, l.name, ...(l.files || [])].some(v => v.toLowerCase().includes(term)));
  return <div className="flex flex-col gap-3">
    <div className="flex flex-wrap items-center justify-between gap-3">
      <div><h2>Public access</h2>
        {q.data && <p className="text-sm text-fg-3">{plural(q.data.links.length, 'active share')} · {plural(q.data.drops, 'enabled drop')}</p>}
      </div>
      <Button variant="danger" disabled={busy} onClick={revoke}>Revoke all public links</Button>
    </div>
    <Input aria-label="Filter public links" placeholder="Search by owner, folder or file" value={search} onChange={e => setSearch(e.target.value)} />
    {q.error && <p>{q.error.message}</p>}
    {q.isPending && <p>Loading…</p>}
    {links?.length === 0 && <Empty title={term ? 'No matching links' : 'No active public shares'} />}
    {links?.map(l => <div key={l.id} className={card}>
      <div className="break-all p-4">
        <div className="font-medium">{l.name}</div>
        <Details link={l} />
        {l.folder && <details open={!!term} className="mt-2">
          <summary className="cursor-pointer">{plural(l.files?.length || 0, 'file')}</summary>
          <ul className="mt-2 max-h-80 overflow-auto text-sm">{l.files?.map((file,i) => <li key={i}>{file}</li>)}</ul>
        </details>}
      </div>
    </div>)}
  </div>;
}
