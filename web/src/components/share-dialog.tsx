import { useQuery } from '@tanstack/react-query';
import { Copy, Pencil, Link as LinkIcon, Trash2 } from 'lucide-react';
import { useState } from 'react';
import { api } from '@/lib/api';
import { plural, timeLeft } from '@/lib/format';
import { keys, queries, queryClient, refresh } from '@/lib/query';
import { baseURL, can, getState } from '@/lib/store';
import type { FileItem, Folder, Share } from '@/lib/types';
import { grid2, noticeSmall } from '@/lib/styles';
import { Check, copyText, fail, More, NO_PRIVACY, PrivacyChecks, QrButton } from './common';
import { openDialog, Modal } from './dialogs';
import { Button } from './ui/button';
import { Input, Select, Textarea } from './ui/input';

const EXPIRY_OPTS: [string, string][] = [['0', 'Never expires'], ['3600', '1 hour'], ['86400', '1 day'], ['604800', '7 days'], ['2592000', '30 days']];

export const shareUrl = (s: Pick<Share, 'token'>) => `${baseURL()}/s/${s.token}`;

export function shareMeta(s: Share) {
  const parts: string[] = [s.recipients?.length ? 'Only ' + s.recipients.join(', ') : 'Anyone with the link'];
  if (s.title) parts.push(s.title);
  if (s.allow_upload) parts.push(s.strip_metadata || s.random_names || s.hide_ip ? 'accepts uploads (private)' : 'accepts uploads');
  if (s.has_password) parts.push('password');
  if (s.log_downloads === false) parts.push('downloads not logged');
  if (s.expires_at) parts.push(timeLeft(s.expires_at));
  parts.push(s.max_downloads ? `${s.downloads}/${s.max_downloads} downloads` : `${s.downloads} downloads`);
  return parts.join(' · ');
}

type Target = { file: FileItem; folder?: undefined } | { folder: Folder; file?: undefined };

function active(s: Share) {
  return (!s.expires_at || s.expires_at >= Date.now()/1000) && (!s.max_downloads || s.downloads < s.max_downloads);
}

function ShareBody({ target }: { target: Target }) {
  const { file, folder } = target;
  const item = file || folder!;
  const q = file ? `file_id=${file.id}&parents=1` : `folder_id=${folder!.id}`;
  const { data: list = [], error, isPending } = useQuery(queries.shares(q));

  async function remove(s: Share) {
    try {
      await api('DELETE', `/api/shares/${s.id}`);
      queryClient.setQueryData(keys.shares(q), list.filter((x) => x.id !== s.id));
      refresh(['shares']);
    } catch (e) { fail(e); }
  }

  return (
    <>
      <div className="flex flex-col gap-2.5">
        {file && <section className="space-y-1 text-sm">
          <strong>Who has access</strong>
          <p>{getState().user?.username} · Owner</p>
          {isPending ? 'Checking links…' : error ? 'Could not load access.' : list.filter(active).length === 0 ? 'No active links' : list.filter(active).map(s =>
            <p key={s.id}>{s.recipients?.length ? s.viewers?.join(', ') || 'No active viewers' : 'Anyone with the link'}{s.has_password && ' + password'} · {s.folder_id ? 'Via folder ' + s.target_name : 'Direct link'}</p>)}
        </section>}
        {list.filter(s => !file || !s.folder_id).map((s) => (
          <div key={s.id} className="flex flex-col gap-1">
            <div className="flex gap-1.5">
              <Input code className="flex-1" value={shareUrl(s)} readOnly data-select="no" onClick={(e) => e.currentTarget.select()} />
              <Button size="icon" type="button" title="Copy" onClick={() => copyText(shareUrl(s))}><Copy /></Button>
              <Button size="icon" title="Edit link" onClick={() => editShareDialog(s)}><Pencil /></Button>
              <QrButton url={shareUrl(s)} name={item.name} />
              <Button variant="danger" size="icon" type="button" title="Remove link" onClick={() => remove(s)}><Trash2 /></Button>
            </div>
            <div className="break-words text-sm text-fg-3">{shareMeta(s)}</div>
          </div>
        ))}
      </div>
      <ShareForm fileId={file?.id} folderId={folder?.id} />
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

export function editShareDialog(link: Share) {
  openDialog((close) => (
    <Modal title={`Edit link for “${link.target_name}”`} close={close}>
      <ShareForm fileId={link.file_id} folderId={link.folder_id} link={link} close={close} />
    </Modal>
  ));
}

function ShareForm({ fileId, folderId, link, close }: {
  fileId?: string; folderId?: string; link?: Share; close?: () => void;
}) {
  const user = getState().user!;
  const maxSecs = user.is_admin ? 0 : (user.max_share_days || 0) * 86400;
  const expOpts: [string, string][] = maxSecs
    ? [...EXPIRY_OPTS.filter(([v]) => +v > 0 && +v < maxSecs), [String(maxSecs), `${plural(user.max_share_days || 0, 'day')} (longest allowed)`]]
    : EXPIRY_OPTS;
  const defaultExp = maxSecs ? String(maxSecs) : '0';
  const [title, setTitle] = useState(link?.title ?? '');
  const [message, setMessage] = useState(link?.message ?? '');
  const [date, setDate] = useState('');
  const [exp, setExp] = useState(link?.expires_at ? 'keep' : defaultExp);
  const [speed, setSpeed] = useState(String(link?.bandwidth || ''));
  const [mark, setMark] = useState(link?.watermark || '');
  const [search, setSearch] = useState('');
  const [replacement, setReplacement] = useState('');
  const results = useQuery({...queries.search(search), enabled: !!search.trim()});
  const [maxd, setMaxd] = useState(String(link?.max_downloads || ''));
  const initialNames = link?.recipients?.join(', ') ?? '';
  const [restricted, setRestricted] = useState(!!initialNames);
  const [names, setNames] = useState(initialNames);
  const recipients = names.split(/[,\s]+/).filter(Boolean);
  const [pw, setPw] = useState('');
  const [removePassword, setRemovePassword] = useState(false);
  const [rights,setRights] = useState<NonNullable<Share['rights']>>(link?.rights || {});
  const grantFor = (name:string) => Object.entries(rights).find(([key])=>key.toLowerCase()===name.toLowerCase())?.[1] ??
    {view:true,download:true,upload:true,edit:false,delete:false,reshare:false};
  const canUpload = !!folderId && can('share_upload');
  const [upload, setUpload] = useState(canUpload && !!link?.allow_upload);
  const [logDl, setLogDl] = useState(link?.log_downloads ?? true);
  const [privacy, setPrivacy] = useState({
    strip_metadata: !!link?.strip_metadata, random_names: !!link?.random_names, hide_ip: !!link?.hide_ip,
  });
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);

  const warn: string[] = [];
  if (!restricted && (open || link) && (removePassword || (!link?.has_password && !pw))) {
    if (folderId && exp === '0') warn.push('Anyone with this link can see everything in this folder.');
    if (upload && exp === '0') warn.push('They can also upload files to it. Set an expiry or password.');
  }

  async function save() {
    const now = Math.floor(Date.now() / 1000);
    const expires = exp === 'keep' ? link!.expires_at! : exp === 'custom' ? Math.floor(Date.parse(date) / 1000) : +exp ? now + +exp : 0;
    if (exp === 'custom' && !(expires > now)) return fail(new Error('Choose a future date and time.'));
    if (maxSecs && expires > now + maxSecs) return fail(new Error(`Choose an expiry within ${plural(user.max_share_days || 0, 'day')}.`));
    setBusy(true);
    try {
      const s = await api<Share>(link ? 'PATCH' : 'POST', link ? `/api/shares/${link.id}` : '/api/shares', {
        rights: restricted ? Object.fromEntries(recipients.map(name=>[name,grantFor(name)])) : undefined,
        recipients: restricted ? (names === initialNames ? undefined : recipients) : (initialNames ? [] : undefined),
        file_id: fileId, folder_id: folderId, password: removePassword ? '' : pw || undefined,
        bandwidth: +speed, watermark: mark.trim(), replacement_id: replacement || undefined,
        title, message, expires_at: expires, max_downloads: +maxd || 0,
        allow_upload: upload, log_downloads: logDl, ...(upload ? privacy : {}),
      });
      refresh(['shares']);
      if (link) { close?.(); return; }
      await copyText(shareUrl(s), 'Link');
      setRights({}); setRestricted(false); setNames(''); setTitle(''); setMessage(''); setDate('');
      setSpeed(''); setMark(''); setPw(''); setMaxd(''); setExp(defaultExp); setOpen(false); setUpload(false); setPrivacy(NO_PRIVACY); setLogDl(true);
    } catch (err) { fail(err); } finally { setBusy(false); }
  }

  const options = (
    <div className="mt-2.5 flex flex-col gap-3">
      <Input aria-label="Link title" placeholder="Link title (optional)" maxLength={120} value={title} onChange={(e) => setTitle(e.target.value)} />
      <Textarea aria-label="Message for recipients" placeholder="Message for recipients (optional)" maxLength={1000} value={message} onChange={(e) => setMessage(e.target.value)} />
      <div className={grid2}>
        <Select aria-label="Link expiry" value={exp} onChange={(e) => setExp(e.target.value)}>
          {link?.expires_at ? <option value="keep">Keep {new Date(link.expires_at * 1000).toLocaleString()}</option> : null}
          {expOpts.map(([v, l]) => <option key={v} value={v}>{l}</option>)}
          <option value="custom">Custom date and time</option>
        </Select>
        <Input type="number" aria-label="Download limit" min="0" placeholder="Unlimited downloads" value={maxd} onChange={(e) => setMaxd(e.target.value)} />
      </div>
      {exp === 'custom' && (
        <label className="grid gap-1 text-sm">
          Expires at (local time)
          <Input type="datetime-local" value={date} onChange={(e) => setDate(e.target.value)} />
        </label>
      )}
      {link && <p className="text-sm text-fg-3">{plural(link.downloads, 'download')} so far. The limit includes past downloads.</p>}
      <Check label="One-time download" checked={+maxd === 1} onChange={v => setMaxd(v ? '1' : '')} />
      {+maxd > 0 && <p className="text-sm">Limited links disable full previews. Each download request uses one slot.{link && link.downloads >= +maxd && ' This limit has already been reached.'}</p>}
      <label>Maximum bandwidth (KiB/s)
        <Input type="number" min="0" max="1000000000" placeholder="Unlimited" value={speed} onChange={e => setSpeed(e.target.value)} />
      </label>
      {!+maxd && <label>PDF and text preview watermark
        <Input maxLength={80} placeholder="Optional overlay, e.g. Confidential" value={mark} onChange={e => setMark(e.target.value)} />
      </label>}
      {link?.file_id && <label>Replace file on this link
        <Input placeholder="Search your files" value={search} onChange={e => {setSearch(e.target.value); setReplacement('')}} />
        {search.trim() && <Select value={replacement} onChange={e => setReplacement(e.target.value)}>
          <option value="">{results.isFetching ? 'Searching…' : results.error ? 'Search failed' : 'Keep current file'}</option>
          {results.data?.files.filter(f => f.id !== fileId).map(f => <option key={f.id} value={f.id}>{f.name} · {f.size} bytes · {new Date(f.created_at*1000).toLocaleString()}</option>)}
        </Select>}
      </label>}
      {link?.has_password && <Check label="Remove password" checked={removePassword} onChange={setRemovePassword} />}
      {!removePassword && <Input type="password" aria-label="Link password" placeholder={link?.has_password ? 'Leave blank to keep password' : 'No password'} autoComplete="new-password" value={pw} onChange={(e) => setPw(e.target.value)} />}
      <Check label="Log each download in my activity" checked={logDl} onChange={setLogDl} />
      {canUpload ? <Check label="People with the link can also upload files here" checked={upload} onChange={setUpload} /> : null}
      {upload ? <div className="pl-6"><PrivacyChecks value={privacy} onChange={setPrivacy} /></div> : null}
      {warn.length ? <p className={noticeSmall}>{warn.join(' ')}</p> : null}
    </div>
  );

  return (
    <>
      <label className="grid gap-1 text-sm">Who can open this link?
        <Select value={restricted ? 'selected' : 'any'} onChange={e => setRestricted(e.target.value === 'selected')}>
          <option value="any">Anyone with the link</option>
          <option value="selected">Selected accounts only</option>
        </Select>
      </label>
      {restricted && <label className="grid gap-1 text-sm">Usernames or @teams
        <Input placeholder="alex, sam" value={names} onChange={e => setNames(e.target.value)} />
        <span className="text-fg-3">These users will see the link in Shared with me after signing in. Other links keep their own settings.</span>
      </label>}
      {restricted && [...new Set(recipients)].map(name=>{
        const grant=grantFor(name);
        return <fieldset key={name} className="grid grid-cols-2 gap-2 rounded-sm border p-3">
          <legend className="px-1 text-sm font-medium">{name}</legend>
          {(['view','download','upload','edit','delete','reshare'] as const).map(key=>{
            if(key==='upload'&&!canUpload)return null;
            return <Check key={key} label={{view:'View',download:'Download',upload:'Upload',edit:'Edit names',delete:'Delete',reshare:'Invite viewers'}[key]}
              checked={key==='upload'?upload&&grant.upload:grant[key]}
              onChange={on=>{
                if(key==='upload'&&on)setUpload(true);
                const next={...grant,[key]:on};
                if(key==='view'&&!on)Object.assign(next,{download:false,edit:false,delete:false,reshare:false});
                if(key!=='upload'&&on)next.view=true;
                setRights({...rights,[name]:next});
              }} />;
          })}
        </fieldset>;
      })}
      {link ? options : <More summary="Options" open={open} onToggle={setOpen}>{options}</More>}
      <Button variant="primary" block type="button" disabled={busy || (restricted && !recipients.length)} onClick={save}>{link ? 'Save changes' : <><LinkIcon />Create link</>}</Button>
    </>
  );
}
