import { useQuery } from '@tanstack/react-query';
import { Copy, Link as LinkIcon, Trash2 } from 'lucide-react';
import { useState } from 'react';
import { api } from '@/lib/api';
import { plural, timeLeft } from '@/lib/format';
import { keys, queries, queryClient, refresh } from '@/lib/query';
import { baseURL, can, getState } from '@/lib/store';
import type { FileItem, Folder, Share } from '@/lib/types';
import { Check, copyText, fail, NO_PRIVACY, PrivacyChecks, QrButton } from './common';
import { openDialog, Modal } from './dialogs';

const EXPIRY_OPTS: [string, string][] = [['0', 'Never expires'], ['3600', '1 hour'], ['86400', '1 day'], ['604800', '7 days'], ['2592000', '30 days']];

export const shareUrl = (s: Pick<Share, 'token'>) => `${baseURL()}/s/${s.token}`;

export function shareMeta(s: Share) {
  const parts: string[] = [];
  if (s.allow_upload) parts.push(s.strip_metadata || s.random_names || s.hide_ip ? 'accepts uploads (private)' : 'accepts uploads');
  if (s.has_password) parts.push('password');
  if (s.log_downloads === false) parts.push('downloads not logged');
  if (s.expires_at) parts.push(timeLeft(s.expires_at));
  parts.push(s.max_downloads ? `${s.downloads}/${s.max_downloads} downloads` : `${s.downloads} downloads`);
  return parts.join(' · ');
}

type Target = { file: FileItem; folder?: undefined } | { folder: Folder; file?: undefined };

function ShareBody({ target }: { target: Target }) {
  const { file, folder } = target;
  const item = file || folder!;
  const q = file ? `file_id=${file.id}` : `folder_id=${folder!.id}`;
  const { data: list = [] } = useQuery(queries.shares(q));

  const user = getState().user!;
  const maxSecs = user.is_admin ? 0 : (user.max_share_days || 0) * 86400;
  const expOpts: [string, string][] = maxSecs
    ? [...EXPIRY_OPTS.filter(([v]) => +v > 0 && +v < maxSecs), [String(maxSecs), `${plural(user.max_share_days || 0, 'day')} (longest allowed)`]]
    : EXPIRY_OPTS;
  const defaultExp = maxSecs ? String(maxSecs) : '0';
  const [exp, setExp] = useState(defaultExp);
  const [maxd, setMaxd] = useState('');
  const [pw, setPw] = useState('');
  const [upload, setUpload] = useState(false);
  const [logDl, setLogDl] = useState(true);
  const [privacy, setPrivacy] = useState(NO_PRIVACY);
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const canUpload = !!folder && can('share_upload');

  const warn: string[] = [];
  if (open) {
    if (folder && !pw && !+exp) warn.push('Anyone with this link can see everything in this folder, including files you add later.');
    if (upload && !pw && !+exp) warn.push('They can also add files to it, using your storage, until you remove the link. Set an expiry or password.');
  }

  const changed = () => refresh(['shares']);

  async function create() {
    setBusy(true);
    try {
      const s = await api<Share>('POST', '/api/shares', {
        file_id: file ? file.id : '', folder_id: folder ? folder.id : '', password: pw,
        expires_at: +exp ? Math.floor(Date.now() / 1000) + +exp : 0, max_downloads: +maxd || 0,
        allow_upload: upload, log_downloads: logDl, ...(upload ? privacy : {}),
      });
      queryClient.setQueryData(keys.shares(q), [s, ...list]);
      changed();
      await copyText(shareUrl(s), 'Link');
      setPw(''); setMaxd(''); setExp(defaultExp); setOpen(false); setUpload(false); setPrivacy(NO_PRIVACY); setLogDl(true);
    } catch (err) { fail(err); } finally { setBusy(false); }
  }

  async function remove(s: Share) {
    try {
      await api('DELETE', `/api/shares/${s.id}`);
      queryClient.setQueryData(keys.shares(q), list.filter((x) => x.id !== s.id));
      changed();
    } catch (e) { fail(e); }
  }

  return (
    <>
      <div className="stack" style={{ gap: 10 }}>
        {list.map((s) => (
          <div key={s.id} className="stack" style={{ gap: 4 }}>
            <div className="linkbox">
              <input className="input" value={shareUrl(s)} readOnly data-select="no" onClick={(e) => e.currentTarget.select()} />
              <button className="btn icon" type="button" title="Copy" onClick={() => copyText(shareUrl(s))}><Copy /></button>
              <QrButton url={shareUrl(s)} name={item.name} />
              <button className="btn icon danger" type="button" title="Remove link" onClick={() => remove(s)}><Trash2 /></button>
            </div>
            <div className="small faint">{shareMeta(s)}</div>
          </div>
        ))}
      </div>
      <details className="more" open={open} onToggle={(e) => setOpen(e.currentTarget.open)}>
        <summary>Options</summary>
        <div className="stack" style={{ marginTop: 10 }}>
          <div className="grid2">
            <select className="input" value={exp} onChange={(e) => setExp(e.target.value)}>
              {expOpts.map(([v, l]) => <option key={v} value={v}>{l}</option>)}
            </select>
            <input className="input" type="number" min="0" placeholder="Unlimited downloads" value={maxd} onChange={(e) => setMaxd(e.target.value)} />
          </div>
          <input className="input" type="text" placeholder="No password" autoComplete="off" value={pw} onChange={(e) => setPw(e.target.value)} />
          <Check label="Log each download in my activity" checked={logDl} onChange={setLogDl} />
          {canUpload ? <Check label="People with the link can also upload files here" checked={upload} onChange={setUpload} /> : null}
          {upload ? <div className="stack" style={{ gap: 10, paddingLeft: 24 }}><PrivacyChecks value={privacy} onChange={setPrivacy} /></div> : null}
          {warn.length ? <p className="notice small">{warn.join(' ')}</p> : null}
        </div>
      </details>
      <button className="btn primary block" type="button" disabled={busy} onClick={create}><LinkIcon />Create link</button>
    </>
  );
}

export function shareDialog(target: Target) {
  const item = target.file || target.folder!;
  openDialog((close) => (
    <Modal title={`Share “${item.name}”`} close={close}>
      <ShareBody target={target} />
    </Modal>
  ));
}
