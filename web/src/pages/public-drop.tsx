import { X } from 'lucide-react';
import { useEffect, useState, type FormEvent, type ReactNode } from 'react';
import { Brand, copyText, Field, FileIcon, PrivacyNote, Progress, useTitle } from '@/components/common';
import { Button } from '@/components/ui/button';
import { Input, Textarea } from '@/components/ui/input';
import { api, errorMessage } from '@/lib/api';
import { fileKind, fmtDate, fmtSize } from '@/lib/format';
import { publicUpload } from '@/lib/store';
import type { Privacy, UploadSlot } from '@/lib/types';
import { filesFromDrop, pickFiles, pool, uploadToSlot } from '@/lib/upload';
import { card, errorBox, grid2, notice, pageLoading } from '@/lib/styles';
import { cn } from '@/lib/utils';

// the card on public pages; its h1 is a size up from the app's
export const PUBLIC_CARD = cn(card, 'w-full max-w-[560px] p-6 max-sm:p-[18px] [&_h1]:text-4xl');
export const FROM = 'mt-1 text-fg-2';

// a click-or-drop area for picking files
export const dropzone = (over: boolean) => cn(
  'cursor-pointer rounded-md border border-dashed bg-surface-2 px-5 py-7 text-center hover:border-brand hover:text-fg-2',
  over ? 'border-brand text-fg-2' : 'border-border-strong text-fg-3',
);
export const DROPZONE_TITLE = 'block font-medium text-fg';

interface DropInfo {
  brand?: string;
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

export function PublicFrame({ children, brand }: { children: ReactNode; brand?: string }) {
  return <div className="flex min-h-screen flex-col items-center px-4 pt-12 pb-10 max-sm:pt-5">{brand ? <strong className="mb-5 text-xl break-all">{brand}</strong> : <Brand />}{children}</div>;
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

type Phase = { kind: 'form' } | { kind: 'sending' } | { kind: 'done'; receipt: string; ok: number; failed: [string, string][] };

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

  if (loadError) return <PublicFrame><div className={PUBLIC_CARD}><h1>Drop not found</h1><p className={FROM}>{loadError}</p></div></PublicFrame>;
  if (!info) return <PublicFrame><div className={cn(PUBLIC_CARD, pageLoading)} /></PublicFrame>;

  const header = (
    <>
      <h1>{info.title}</h1>
      <p className={FROM}>{`Send files to ${info.owner}`}</p>
      {info.description ? <p className="mt-3 break-words whitespace-pre-wrap">{info.description}</p> : null}
    </>
  );

  if (info.closed) {
    return <PublicFrame brand={info.brand}><div className={PUBLIC_CARD}>{header}<p className={cn(notice, 'mt-[18px]')}>{`This drop is closed: ${info.closed}`}</p></div></PublicFrame>;
  }
  if (info.password_required && password === null) {
    return (
      <PublicFrame brand={info.brand}>
        <div className={PUBLIC_CARD}>
          <h1>{info.title}</h1>
          <p className={FROM}>{`Send files to ${info.owner}`}</p>
          <Unlock slug={slug} onUnlock={(pw, description) => { setPassword(pw); setInfo({ ...info, description }); }} />
        </div>
      </PublicFrame>
    );
  }
  return (
    <PublicFrame brand={info.brand}>
      <div className={PUBLIC_CARD}>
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
    <form className="mt-5 flex flex-col gap-3" onSubmit={submit}>
      <Field label="This drop is password-protected">
        <Input type="password" placeholder="Password" autoComplete="off" autoFocus value={pw} onChange={(e) => setPw(e.target.value)} />
      </Field>
      {error ? <div className={errorBox}>{error}</div> : null}
      <Button variant="primary" size="lg" type="submit">Continue</Button>
    </form>
  );
}

let pickId = 1;

export const PFILE = 'flex items-center gap-2.5 border-b py-[7px] last:border-b-0';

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
    let receipt = '';
    try { await api('POST', `/api/p/submissions/${sub.submission_id}/finish`, undefined, { 'X-Submission-Token': sub.token });
      receipt = `/receipt/${sub.submission_id}#${sub.token}`;
    } catch { /* Uploaded files can still be recovered by the owner. */ }
    setPhase({ kind: 'done', receipt, ok: items.length - failed.length, failed });
  }

  if (phase.kind === 'done') {
    const { ok, failed } = phase;
    return (
      <div className="pt-2 pb-0.5">
        <h1>{ok ? 'Files sent' : 'Upload failed'}</h1>
        <p className="mt-1.5 text-fg-2">{ok ? `${ok} file${ok > 1 ? 's' : ''} delivered to ${info.owner}.` : 'Nothing could be uploaded.'}</p>
        {failed.length ? <div className={cn(errorBox, 'mt-3.5 text-left')}>{failed.map(([n, m], i) => <div key={i}>{`${n}: ${m}`}</div>)}</div> : null}
        {ok > 0 && <p className="mt-3">{phase.receipt ? <a className="underline" href={phase.receipt}>View receipt and review status</a> : 'Receipt unavailable'}</p>}
        <Button className="mt-5" onClick={again}>Send more files</Button>
      </div>
    );
  }

  const sending = phase.kind === 'sending';
  const list = (
    <div className="flex flex-col">
      {picked.map((p) => (
        <div key={p.id} className={PFILE}>
          <FileIcon name={p.file.name} mime={p.file.type} />
          <div className="min-w-0 flex-1">
            <div className={cn('truncate', (p.error || p.failed) && 'text-danger')}>{p.file.name}</div>
            <div className="text-sm text-fg-3">{p.failed || p.error || fmtSize(p.file.size)}</div>
            <Progress className="mt-1 h-0.5" pct={p.file.size ? (p.loaded / p.file.size) * 100 : p.loaded ? 100 : 0} />
          </div>
          {sending ? null : <Button variant="ghost" size="icon-sm" type="button" title="Remove" onClick={() => setPicked(picked.filter((x) => x.id !== p.id))}><X /></Button>}
        </div>
      ))}
    </div>
  );

  if (sending) {
    const totalBytes = total || 1;
    return (
      <>
        {header}
        <div className="mt-[22px] flex flex-col gap-3">
          <div className="flex items-center gap-2">
            <h2 className="min-w-0 flex-1">Uploading…</h2>
            <div className="text-sm text-fg-2">{progress.done ? `${fmtSize(progress.done)} of ${fmtSize(totalBytes)}${progress.secs > 2 ? ` · ${fmtSize(progress.rate)}/s` : ''}` : 'Starting…'}</div>
          </div>
          <Progress className="h-1 rounded-[2px]" pct={(progress.done / totalBytes) * 100} />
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
      {chips.length ? <div className="mt-3.5 flex flex-wrap gap-x-4 gap-y-1 text-sm text-fg-3">{chips.map((c) => <span key={c} className="whitespace-nowrap">{c}</span>)}</div> : null}
      <PrivacyNote privacy={info.privacy} />
      <div className="mt-[22px] flex flex-col gap-3.5">
        <div
          className={dropzone(over)} tabIndex={0} role="button"
          onClick={choose}
          onKeyDown={(e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); void choose(); } }}
          onDragOver={(e) => { e.preventDefault(); setOver(true); }}
          onDragLeave={() => setOver(false)}
          onDrop={async (e) => { e.preventDefault(); setOver(false); addFiles((await filesFromDrop(e.dataTransfer)).map((g) => g.file)); }}
        >
          <strong className={DROPZONE_TITLE}>Drop files here</strong><span>or click to choose them</span>
        </div>
        {list}
        <div className={grid2}>
          <Field label={info.require_name ? 'Your name' : 'Your name (optional)'}>
            <Input placeholder={info.require_name ? 'Required' : 'Optional'} maxLength={100} autoComplete="name" value={who.name} onChange={(e) => setWho({ ...who, name: e.target.value })} />
          </Field>
          <Field label={info.require_email ? 'Your email' : 'Email (optional)'}>
            <Input type="email" placeholder={info.require_email ? 'Required' : 'Optional'} maxLength={200} autoComplete="email" value={who.email} onChange={(e) => setWho({ ...who, email: e.target.value })} />
          </Field>
        </div>
        {info.allow_message ? (
          <Field label="Message">
            <Textarea placeholder="Optional message" rows={2} maxLength={2000} value={who.message} onChange={(e) => setWho({ ...who, message: e.target.value })} />
          </Field>
        ) : null}
        {problem || error ? <div className={errorBox}>{problem || error}</div> : null}
        <Button variant="primary" size="lg" block type="button" disabled={!picked.length || !!problem} onClick={send}>
          <span>{picked.length ? `Send ${picked.length} file${picked.length > 1 ? 's' : ''} · ${fmtSize(total)}` : 'Send files'}</span>
        </Button>
      </div>
    </>
  );
}

export function ReceiptPage({ id }: { id: string }) {
  useTitle('Upload receipt');
  const [result, setResult] = useState<{ files: number; decision: string }>();
  const [error, setError] = useState('');
  useEffect(() => {
    api<{ files: number; decision: string }>('GET', '/api/p/submissions/' + encodeURIComponent(id) + '/receipt',
      undefined, { 'X-Submission-Token': location.hash.slice(1) }).then(setResult).catch(e => setError(errorMessage(e)));
  }, [id]);
  return <PublicFrame><div className={PUBLIC_CARD}>
    <h1>Upload receipt</h1>
    {result ? <>
      <p className="my-4">{result.files} received · {result.decision || 'Awaiting review'}</p>
      <p>Save this private link to check the decision later.</p>
      <Button className="mt-4" onClick={() => copyText(location.href)}>Copy receipt link</Button>
    </> : <p>{error || 'Loading…'}</p>}
  </div></PublicFrame>;
}
