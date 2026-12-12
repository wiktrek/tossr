import { Download, Eye, Folder, Lock } from 'lucide-react';
import { useEffect, useState, type FormEvent } from 'react';
import { fail, FileIcon, FileThumb, FolderIcon, PrivacyNote, toast, useTitle } from '@/components/common';
import { previewDialog } from '@/components/preview';
import { api, ApiError, errorMessage } from '@/lib/api';
import { fmtSize, plural, previewKind, timeLeft } from '@/lib/format';
import { publicUpload } from '@/lib/store';
import type { FileItem, Privacy, UploadSlot } from '@/lib/types';
import { filesFromDrop, pickFiles, pool, uploadToSlot, type PickedFile } from '@/lib/upload';
import { cn } from '@/lib/utils';
import { PublicFrame } from './public-drop';

interface ShareInfo {
  name: string;
  type: 'file' | 'folder';
  owner: string;
  files: FileItem[];
  total_size: number;
  expires_at?: number;
  downloads_left?: number;
  allow_upload?: boolean;
  max_file_size?: number;
  parallel_uploads?: number;
  privacy?: Privacy;
}

type Load = { kind: 'loading' } | { kind: 'ok'; info: ShareInfo } | { kind: 'locked'; name?: string } | { kind: 'error'; message: string };

const keyName = (token: string) => `share:${token}`;
function savedKey(token: string) {
  try { return sessionStorage.getItem(keyName(token)) || ''; } catch { return ''; }
}

export function PublicSharePage({ token }: { token: string }) {
  const [key, setKey] = useState(() => savedKey(token)); // unlock key for password-protected links, kept for this tab
  const [load, setLoad] = useState<Load>({ kind: 'loading' });
  const [round, setRound] = useState(0);
  const t = encodeURIComponent(token);
  const q = key ? `?k=${encodeURIComponent(key)}` : '';
  useTitle(load.kind === 'ok' ? load.info.name : undefined);

  useEffect(() => {
    let live = true;
    api<ShareInfo>('GET', `/api/p/shares/${t}${q}`).then(
      (info) => { if (live) setLoad({ kind: 'ok', info }); },
      (e) => {
        if (!live) return;
        if (e instanceof ApiError && e.data.password_required) setLoad({ kind: 'locked', name: e.data.name });
        else setLoad({ kind: 'error', message: errorMessage(e) });
      },
    );
    return () => { live = false; };
  }, [t, q, round]);

  if (load.kind === 'loading') return <PublicFrame><div className="card public-card page-loading" /></PublicFrame>;
  if (load.kind === 'error') return <PublicFrame><div className="card public-card"><h1>Link unavailable</h1><p className="from">{load.message}</p></div></PublicFrame>;
  if (load.kind === 'locked') {
    return (
      <PublicFrame>
        <Unlock t={t} name={load.name} onKey={(k) => {
          try { sessionStorage.setItem(keyName(token), k); } catch { /* ignore */ }
          setKey(k);
        }} />
      </PublicFrame>
    );
  }

  const { info } = load;
  const fileUrl = (f: FileItem) => `/api/p/shares/${t}/files/${f.id}${q}`;
  const single = info.type === 'file' ? info.files[0] : undefined;
  const meta = [`Shared by ${info.owner}`, plural(info.files.length, 'file'), fmtSize(info.total_size)];
  if (info.expires_at) meta.push(timeLeft(info.expires_at));
  if (info.downloads_left && info.downloads_left > 0) meta.push(`${plural(info.downloads_left, 'download')} left`);

  return (
    <PublicFrame>
      <div className="card public-card">
        <div className="row">
          {single ? <FileIcon name={single.name} mime={single.mime} /> : <FolderIcon icon={Folder} />}
          <h1 className="grow" style={{ wordBreak: 'break-word' }}>{info.name}</h1>
        </div>
        <p className="from">{meta.join(' · ')}</p>
        {info.allow_upload ? <ShareUploader t={t} q={q} info={info} done={() => setRound(round + 1)} /> : null}
        {single && previewKind(single) === 'image' ? (
          <div className="preview-box" style={{ marginTop: 18 }}><img src={fileUrl(single) + (q ? '&' : '?') + 'inline=1'} alt={single.name} /></div>
        ) : null}
        <div className="stack" style={{ marginTop: 18 }}>
          {single ? (
            <a className="btn primary lg block" href={fileUrl(single)}><Download />{`Download · ${fmtSize(single.size)}`}</a>
          ) : (
            <>
              {info.files.length > 1 ? <a className="btn primary lg block" href={`/api/p/shares/${t}/zip${q}`}><Download />{`Download all as zip · ${fmtSize(info.total_size)}`}</a> : null}
              {info.files.length ? (
                <div className="pfiles">
                  {info.files.map((f) => (
                    <div key={f.id} className="pfile">
                      <FileThumb file={f} url={`/api/p/shares/${t}/thumbs/${f.id}${q}`} />
                      <div className="grow" style={{ minWidth: 0 }}>
                        <div className="label ellipsis" title={f.path || f.name}>{f.path || f.name}</div>
                        <div className="small faint">{fmtSize(f.size)}</div>
                      </div>
                      {previewKind(f) ? <button className="btn ghost icon sm" title="Preview" onClick={() => previewDialog(f, fileUrl(f))}><Eye /></button> : null}
                      <a className="btn sm" href={fileUrl(f)}><Download /><span className="hide-sm">Download</span></a>
                    </div>
                  ))}
                </div>
              ) : <p className="muted">This folder is empty.</p>}
            </>
          )}
        </div>
      </div>
    </PublicFrame>
  );
}

function Unlock({ t, name, onKey }: { t: string; name?: string; onKey: (k: string) => void }) {
  const [pw, setPw] = useState('');
  const [error, setError] = useState('');
  async function submit(e: FormEvent) {
    e.preventDefault();
    try {
      const r = await api<{ key: string }>('POST', `/api/p/shares/${t}/unlock`, { password: pw });
      onKey(r.key);
    } catch (ex) { setError(errorMessage(ex)); }
  }
  return (
    <div className="card public-card">
      <div className="row"><FolderIcon icon={Lock} /><h1 className="grow ellipsis">{name || 'Protected'}</h1></div>
      <p className="from">This link is password-protected.</p>
      <form className="stack" style={{ marginTop: 18 }} onSubmit={submit}>
        <input className="input" type="password" placeholder="Password" autoFocus value={pw} onChange={(e) => setPw(e.target.value)} />
        {error ? <div className="error-box">{error}</div> : null}
        <button className="btn primary lg" type="submit">Unlock</button>
      </form>
    </div>
  );
}

// upload area on a folder link that accepts uploads
function ShareUploader({ t, q, info, done }: { t: string; q: string; info: ShareInfo; done: () => void }) {
  const [over, setOver] = useState(false);
  const [busy, setBusy] = useState<{ count: number; loaded: number; total: number } | null>(null);
  const [failed, setFailed] = useState<string[]>([]);

  async function send(entries: PickedFile[]) {
    if (busy || !entries.length) return;
    const tooBig = info.max_file_size ? entries.find((e) => e.file.size > info.max_file_size!) : null;
    if (tooBig) return fail(new Error(`${tooBig.file.name} is larger than ${fmtSize(info.max_file_size)}`));
    publicUpload.busy = true;
    const total = entries.reduce((n, e) => n + e.file.size, 0) || 1;
    const loaded = entries.map(() => 0);
    let frame = 0;
    const paint = () => { frame = 0; setBusy({ count: entries.length, total, loaded: loaded.reduce((a, b) => a + b, 0) }); };
    const update = () => { if (!frame) frame = requestAnimationFrame(paint); };
    paint();
    const errs: string[] = [];
    try {
      const res = await api<{ uploads: UploadSlot[]; chunk_size: number }>('POST', `/api/p/shares/${t}/uploads${q}`, {
        files: entries.map((e) => ({ name: e.file.name, size: e.file.size, path: e.path })),
      });
      await pool(entries.map((e, i) => [e, res.uploads[i], i] as const), info.parallel_uploads || 3, async ([e, slot, i]) => {
        try {
          await uploadToSlot(slot, e.file, res.chunk_size, (n) => { loaded[i] = n; update(); }, () => false);
        } catch (err) { errs.push(`${e.file.name}: ${errorMessage(err)}`); }
      });
    } catch (err) { errs.push(errorMessage(err)); }
    publicUpload.busy = false;
    if (errs.length) { setFailed(errs); return; }
    setBusy(null);
    toast(`${plural(entries.length, 'file')} uploaded`);
    done();
  }

  const choose = async () => send((await pickFiles()).map((file) => ({ file, path: '' })));

  return (
    <div className="stack" style={{ marginTop: 18, gap: 8 }}>
      {busy ? null : (
        <div
          className={cn('dropzone', over && 'over')} tabIndex={0} role="button"
          onClick={choose}
          onKeyDown={(e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); void choose(); } }}
          onDragOver={(e) => { e.preventDefault(); setOver(true); }}
          onDragLeave={() => setOver(false)}
          onDrop={async (e) => { e.preventDefault(); setOver(false); void send(await filesFromDrop(e.dataTransfer)); }}
        >
          <strong>Add files to this folder</strong>
          <span>{info.max_file_size ? `Drop them here or click to choose. Up to ${fmtSize(info.max_file_size)} per file.` : 'Drop them here or click to choose.'}</span>
        </div>
      )}
      <PrivacyNote privacy={info.privacy} />
      {busy ? (
        <div className="stack" style={{ gap: 6 }}>
          {failed.length ? (
            <>
              <div className="error-box">{failed.map((f, i) => <div key={i}>{f}</div>)}</div>
              <button className="btn" type="button" style={{ alignSelf: 'flex-start' }} onClick={() => { setBusy(null); setFailed([]); done(); }}>Back to the folder</button>
            </>
          ) : (
            <>
              <div className="big-progress"><div style={{ width: `${(busy.loaded / busy.total) * 100}%` }} /></div>
              <div className="small muted">{`Uploading ${plural(busy.count, 'file')}: ${fmtSize(busy.loaded)} of ${fmtSize(busy.total)}`}</div>
            </>
          )}
        </div>
      ) : null}
    </div>
  );
}

