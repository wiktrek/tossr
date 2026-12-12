import { X } from 'lucide-react';
import { useEffect, useState, type FormEvent, type ReactNode } from 'react';
import { Brand, Field, FileIcon, PrivacyNote, useTitle } from '@/components/common';
import { api, errorMessage } from '@/lib/api';
import { fileKind, fmtDate, fmtSize } from '@/lib/format';
import { publicUpload } from '@/lib/store';
import type { Privacy, UploadSlot } from '@/lib/types';
import { filesFromDrop, pickFiles, pool, uploadToSlot } from '@/lib/upload';
import { cn } from '@/lib/utils';

interface DropInfo {
  title: string;
  owner: string;
  description?: string;
  closed?: string;
  password_required?: boolean;
  max_file_size?: number;
  max_files?: number;
  remaining_bytes: number;
  allowed_types?: string;
  expires_at?: number;
  require_name?: boolean;
  require_email?: boolean;
  allow_message?: boolean;
  parallel_uploads?: number;
  privacy?: Privacy;
}

export function PublicFrame({ children }: { children: ReactNode }) {
  return <div className="public"><Brand />{children}</div>;
}

function extOk(name: string, rules?: string) {
  if (!rules) return true;
  const ext = '.' + (name.split('.').pop() || '').toLowerCase();
  const kind = fileKind(name);
  return rules.split(',').some((r) => {
    if (r.startsWith('.')) return ext === r;
    if (r.endsWith('/*')) return r.startsWith(kind + '/') || (r === 'text/*' && ['.txt', '.md', '.csv'].includes(ext));
    return false;
  });
}

type Phase = { kind: 'form' } | { kind: 'sending' } | { kind: 'done'; ok: number; failed: [string, string][] };

interface Picked { id: number; file: File; error: string; loaded: number; failed?: string }

export function PublicDropPage({ slug }: { slug: string }) {
  const [info, setInfo] = useState<DropInfo | null>(null);
  const [loadError, setLoadError] = useState('');
  const [password, setPassword] = useState<string | null>(null);
  const [round, setRound] = useState(0); // "send more files" starts over
  useTitle(info?.title);

  useEffect(() => {
    let live = true;
    api<DropInfo>('GET', `/api/p/drops/${encodeURIComponent(slug)}`)
      .then((d) => { if (live) setInfo(d); })
      .catch((e) => { if (live) setLoadError(errorMessage(e)); });
    return () => { live = false; };
  }, [slug, round]);

  if (loadError) return <PublicFrame><div className="card public-card"><h1>Drop not found</h1><p className="from">{loadError}</p></div></PublicFrame>;
  if (!info) return <PublicFrame><div className="card public-card page-loading" /></PublicFrame>;

  const header = (
    <>
      <h1>{info.title}</h1>
      <p className="from">{`Send files to ${info.owner}`}</p>
      {info.description ? <p className="descr">{info.description}</p> : null}
    </>
  );

  if (info.closed) {
    return <PublicFrame><div className="card public-card">{header}<p className="notice" style={{ marginTop: 18 }}>{`This drop is closed: ${info.closed}`}</p></div></PublicFrame>;
  }
  if (info.password_required && password === null) {
    return (
      <PublicFrame>
        <div className="card public-card">
          <h1>{info.title}</h1>
          <p className="from">{`Send files to ${info.owner}`}</p>
          <Unlock slug={slug} onUnlock={(pw, description) => { setPassword(pw); setInfo({ ...info, description }); }} />
        </div>
      </PublicFrame>
    );
  }
  return (
    <PublicFrame>
      <div className="card public-card">
        <DropForm key={round} slug={slug} info={info} password={password || ''} header={header} again={() => { setInfo(null); setRound(round + 1); }} />
      </div>
    </PublicFrame>
  );
}

function Unlock({ slug, onUnlock }: { slug: string; onUnlock: (pw: string, description?: string) => void }) {
  const [pw, setPw] = useState('');
  const [error, setError] = useState('');
  async function submit(e: FormEvent) {
    e.preventDefault();
    try {
      const r = await api<{ description?: string }>('POST', `/api/p/drops/${encodeURIComponent(slug)}/unlock`, undefined, { 'X-Drop-Password': pw });
      onUnlock(pw, r.description);
    } catch (ex) { setError(errorMessage(ex)); }
  }
  return (
    <form className="stack" style={{ marginTop: 20 }} onSubmit={submit}>
      <Field label="This drop is password-protected">
        <input className="input" type="password" placeholder="Password" autoComplete="off" autoFocus value={pw} onChange={(e) => setPw(e.target.value)} />
      </Field>
      {error ? <div className="error-box">{error}</div> : null}
      <button className="btn primary lg" type="submit">Continue</button>
    </form>
  );
}

let pickId = 1;

function DropForm({ slug, info, password, header, again }: { slug: string; info: DropInfo; password: string; header: ReactNode; again: () => void }) {
  const [picked, setPicked] = useState<Picked[]>([]);
  const [who, setWho] = useState({ name: '', email: '', message: '' });
  const [error, setError] = useState('');
  const [phase, setPhase] = useState<Phase>({ kind: 'form' });
  const [over, setOver] = useState(false);
  const [progress, setProgress] = useState({ done: 0, rate: 0, secs: 0 });

  const accept = (info.allowed_types || '').split(',').filter(Boolean).join(',');
  const validate = (file: File) => {
    if (info.max_file_size && file.size > info.max_file_size) return `Too large (max ${fmtSize(info.max_file_size)})`;
    if (!extOk(file.name, info.allowed_types)) return 'File type not accepted';
    return '';
  };
  const addFiles = (files: File[]) => setPicked((cur) => [
    ...cur,
    ...files.filter((f) => !cur.some((p) => p.file.name === f.name && p.file.size === f.size))
      .map((file) => ({ id: pickId++, file, error: validate(file), loaded: 0 })),
  ]);
  const total = picked.reduce((n, p) => n + p.file.size, 0);

  let problem = '';
  if (picked.some((p) => p.error)) problem = 'Remove the files marked in red to continue.';
  else if (info.max_files && picked.length > info.max_files) problem = `You can send at most ${info.max_files} files.`;
  else if (info.remaining_bytes >= 0 && total > info.remaining_bytes) problem = `These files are too large — only ${fmtSize(info.remaining_bytes)} of space left.`;

  async function send() {
    setError('');
    setPhase({ kind: 'sending' });
    let sub: { submission_id: string; token: string; uploads: UploadSlot[]; chunk_size: number };
    try {
      sub = await api('POST', `/api/p/drops/${encodeURIComponent(slug)}/submissions`, {
        name: who.name, email: who.email, message: info.allow_message ? who.message : '',
        files: picked.map((p) => ({ name: p.file.name, size: p.file.size })),
      }, info.password_required ? { 'X-Drop-Password': password } : {});
    } catch (e) {
      setError(errorMessage(e));
      setPhase({ kind: 'form' });
      return;
    }
    publicUpload.busy = true;
    const items = picked;
    const started = Date.now();
    const loaded = new Map<number, number>();
    let frame = 0;
    const paint = () => {
      frame = 0;
      setPicked((cur) => cur.map((p) => ({ ...p, loaded: loaded.get(p.id) ?? p.loaded })));
      const done = [...loaded.values()].reduce((a, b) => a + b, 0);
      const secs = (Date.now() - started) / 1000;
      setProgress({ done, secs, rate: done / Math.max(secs, 0.1) });
    };
    const update = (id: number, n: number) => { loaded.set(id, n); if (!frame) frame = requestAnimationFrame(paint); };
    const failed: [string, string][] = [];
    await pool(items.map((p, i) => [p, sub.uploads[i]] as const), info.parallel_uploads || 3, async ([p, slot]) => {
      try {
        await uploadToSlot(slot, p.file, sub.chunk_size, (n) => update(p.id, n), () => false);
        update(p.id, p.file.size);
      } catch (e) {
        failed.push([p.file.name, errorMessage(e)]);
        setPicked((cur) => cur.map((x) => (x.id === p.id ? { ...x, failed: errorMessage(e) } : x)));
      }
    });
    publicUpload.busy = false;
    try { await api('POST', `/api/p/submissions/${sub.submission_id}/finish`, undefined, { 'X-Submission-Token': sub.token }); } catch { /* ignore */ }
    setPhase({ kind: 'done', ok: items.length - failed.length, failed });
  }

  if (phase.kind === 'done') {
    const { ok, failed } = phase;
    return (
      <div className="success">
        <h1>{ok ? 'Files sent' : 'Upload failed'}</h1>
        <p className="muted" style={{ marginTop: 6 }}>{ok ? `${ok} file${ok > 1 ? 's' : ''} delivered to ${info.owner}.` : 'Nothing could be uploaded.'}</p>
        {failed.length ? <div className="error-box" style={{ marginTop: 14, textAlign: 'left' }}>{failed.map(([n, m], i) => <div key={i}>{`${n}: ${m}`}</div>)}</div> : null}
        <button className="btn" style={{ marginTop: 20 }} onClick={again}>Send more files</button>
      </div>
    );
  }

  const sending = phase.kind === 'sending';
  const list = (
    <div className="pfiles">
      {picked.map((p) => (
        <div key={p.id} className={cn('pfile', (p.error || p.failed) && 'bad')}>
          <FileIcon name={p.file.name} mime={p.file.type} />
          <div className="grow" style={{ minWidth: 0 }}>
            <div className="label ellipsis">{p.file.name}</div>
            <div className="small faint">{p.failed || p.error || fmtSize(p.file.size)}</div>
            <div className="bar"><div style={{ width: `${p.file.size ? (p.loaded / p.file.size) * 100 : p.loaded ? 100 : 0}%` }} /></div>
          </div>
          {sending ? null : <button className="btn ghost icon sm" type="button" title="Remove" onClick={() => setPicked(picked.filter((x) => x.id !== p.id))}><X /></button>}
        </div>
      ))}
    </div>
  );

  if (sending) {
    const totalBytes = total || 1;
    return (
      <>
        {header}
        <div className="stack" style={{ marginTop: 22 }}>
          <div className="row">
            <h2 className="grow">Uploading…</h2>
            <div className="small muted">{progress.done ? `${fmtSize(progress.done)} of ${fmtSize(totalBytes)}${progress.secs > 2 ? ` · ${fmtSize(progress.rate)}/s` : ''}` : 'Starting…'}</div>
          </div>
          <div className="big-progress"><div style={{ width: `${(progress.done / totalBytes) * 100}%` }} /></div>
          {list}
        </div>
      </>
    );
  }

  const chips: string[] = [];
  if (info.max_file_size) chips.push(`Up to ${fmtSize(info.max_file_size)} per file`);
  if (info.max_files) chips.push(`Max ${info.max_files} files`);
  if (info.remaining_bytes >= 0) chips.push(`${fmtSize(info.remaining_bytes)} left`);
  if (info.allowed_types) chips.push(info.allowed_types.split(',').join(' '));
  if (info.expires_at) chips.push(`Closes ${fmtDate(info.expires_at)}`);
  const choose = async () => addFiles(await pickFiles({ accept }));

  return (
    <>
      {header}
      {chips.length ? <div className="chips">{chips.map((c) => <span key={c} className="badge">{c}</span>)}</div> : null}
      <PrivacyNote privacy={info.privacy} />
      <div className="stack" style={{ marginTop: 22, gap: 14 }}>
        <div
          className={cn('dropzone', over && 'over')} tabIndex={0} role="button"
          onClick={choose}
          onKeyDown={(e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); void choose(); } }}
          onDragOver={(e) => { e.preventDefault(); setOver(true); }}
          onDragLeave={() => setOver(false)}
          onDrop={async (e) => { e.preventDefault(); setOver(false); addFiles((await filesFromDrop(e.dataTransfer)).map((g) => g.file)); }}
        >
          <strong>Drop files here</strong><span>or click to choose them</span>
        </div>
        {list}
        <div className="grid2">
          <Field label={info.require_name ? 'Your name' : 'Your name (optional)'}>
            <input className="input" placeholder={info.require_name ? 'Required' : 'Optional'} maxLength={100} autoComplete="name" value={who.name} onChange={(e) => setWho({ ...who, name: e.target.value })} />
          </Field>
          <Field label={info.require_email ? 'Your email' : 'Email (optional)'}>
            <input className="input" type="email" placeholder={info.require_email ? 'Required' : 'Optional'} maxLength={200} autoComplete="email" value={who.email} onChange={(e) => setWho({ ...who, email: e.target.value })} />
          </Field>
        </div>
        {info.allow_message ? (
          <Field label="Message">
            <textarea className="input" placeholder="Optional message" rows={2} maxLength={2000} value={who.message} onChange={(e) => setWho({ ...who, message: e.target.value })} />
          </Field>
        ) : null}
        {problem || error ? <div className="error-box">{problem || error}</div> : null}
        <button className="btn primary lg block" type="button" disabled={!picked.length || !!problem} onClick={send}>
          <span>{picked.length ? `Send ${picked.length} file${picked.length > 1 ? 's' : ''} · ${fmtSize(total)}` : 'Send files'}</span>
        </button>
      </div>
    </>
  );
}
