import { Download, Eye, Folder, Lock } from 'lucide-react';
import { useEffect, useState, type FormEvent } from 'react';
import { fail, FileIcon, FileThumb, FolderIcon, PrivacyNote, Progress, toast, useTitle } from '@/components/common';
import { PREVIEW_BOX, previewDialog } from '@/components/preview';
import { Button, buttonVariants } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { api, ApiError, errorMessage } from '@/lib/api';
import { fmtSize, plural, previewKind, timeLeft } from '@/lib/format';
import { publicUpload } from '@/lib/store';
import type { FileItem, Privacy, UploadSlot } from '@/lib/types';
import { filesFromDrop, pickFiles, pool, uploadToSlot, type PickedFile } from '@/lib/upload';
import { errorBox, pageLoading } from '@/lib/styles';
import { cn } from '@/lib/utils';
import { DROPZONE_TITLE, dropzone, FROM, PFILE, PUBLIC_CARD, PublicFrame } from './public-drop';

const BIG_BUTTON = buttonVariants({ variant: 'primary', size: 'lg', block: true });

interface ShareInfo {
  rights: import('@/lib/types').Grant;
  limited?: boolean;
  watermark?: string;
  title: string;
  message: string;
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
  useTitle(load.kind === 'ok' ? load.info.title || load.info.name : undefined);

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

  if (load.kind === 'loading') return <PublicFrame><div className={cn(PUBLIC_CARD, pageLoading)} /></PublicFrame>;
  if (load.kind === 'error') return <PublicFrame><div className={PUBLIC_CARD}><h1>Link unavailable</h1><p className={FROM}>{load.message}</p></div></PublicFrame>;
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
  async function manage(action:string,file?:FileItem){
    const name=action==='delete' ? (confirm('Delete '+file?.name+'?')?'yes':'') :
      prompt(action==='edit'?'New file name':'Invite a viewer by username',file?.name || '');
    if(!name)return;
    try{
      await api('POST','/api/p/shares/'+t+'/manage'+q,{action,id:file?.id,name});
      toast('Saved');setRound(n=>n+1);
    }catch(e){fail(e);}
  }
  const actions=(f:FileItem)=><>
    {info.rights.edit && <Button size="sm" onClick={()=>manage('edit',f)}>Rename</Button>}
    {info.rights.delete && <Button size="sm" onClick={()=>manage('delete',f)}>Delete</Button>}
  </>;
  const single = info.type === 'file' ? info.files[0] : undefined;
  const meta = [`Shared by ${info.owner}`, plural(info.files.length, 'file'), fmtSize(info.total_size)];
  if (info.expires_at) meta.push(timeLeft(info.expires_at));
  if (info.downloads_left && info.downloads_left > 0) meta.push(`${plural(info.downloads_left, 'download')} left`);

  return (
    <PublicFrame>
      <div className={PUBLIC_CARD}>
        <div className="flex items-center gap-2">
          {single ? <FileIcon name={single.name} mime={single.mime} /> : <FolderIcon icon={Folder} />}
          <h1 className="min-w-0 flex-1 break-words">{info.title || info.name}</h1>
        </div>
        {info.title && <p className="break-words text-fg-3">{info.name}</p>}
        <p className={FROM}>{meta.join(' · ')}</p>
        {info.message && <p className="mt-4 whitespace-pre-wrap break-words">{info.message}</p>}
        {info.rights.reshare && <Button className="mt-3" onClick={()=>manage('reshare')}>Invite a viewer</Button>}
        {info.allow_upload ? <ShareUploader t={t} q={q} info={info} done={() => setRound(round + 1)} /> : null}
        {!info.limited && single && previewKind(single) === 'image' ? (
          <div className={cn(PREVIEW_BOX, 'mt-[18px]')}><img className="max-h-[72vh] max-w-full" src={fileUrl(single) + (q ? '&' : '?') + 'inline=1'} alt={single.name} /></div>
        ) : null}
        {!info.limited && single && ['pdf','text'].includes(previewKind(single) || '') && <Button className="mt-4" onClick={() => previewDialog(single, fileUrl(single), info.watermark)}><Eye /> Preview document</Button>}
        <div className="mt-[18px] flex flex-col gap-3">
          {single ? (
            <>{actions(single)}{!info.limited && previewKind(single) === "zip" && <Button onClick={() => previewDialog(single, fileUrl(single))}>View ZIP contents</Button>}{info.rights.download && <a className={BIG_BUTTON} href={fileUrl(single)}><Download />{`Download · ${fmtSize(single.size)}`}</a>}</>
          ) : (
            <>
              {info.rights.download && info.files.length > 1 ? <a className={BIG_BUTTON} href={`/api/p/shares/${t}/zip${q}`}><Download />{`Download all as zip · ${fmtSize(info.total_size)}`}</a> : null}
              {info.files.length ? (
                <div className="flex flex-col">
                  {info.files.map((f) => (
                    <div key={f.id} className={PFILE}>
                      <FileThumb file={f} url={`/api/p/shares/${t}/thumbs/${f.id}${q}`} />
                      <div className="min-w-0 flex-1">
                        <div className="truncate" title={f.path || f.name}>{f.path || f.name}</div>
                        <div className="text-sm text-fg-3">{fmtSize(f.size)}</div>
                      </div>
                      {!info.limited && previewKind(f) ? <Button variant="ghost" size="icon-sm" title="Preview" onClick={() => previewDialog(f, fileUrl(f), info.watermark)}><Eye /></Button> : null}
                      {actions(f)}{info.rights.download && <a className={buttonVariants({ size: 'sm' })} href={fileUrl(f)}><Download /><span className="max-md:hidden">Download</span></a>}
                    </div>
                  ))}
                </div>
              ) : <p className="text-fg-2">{info.rights.view?'This folder is empty.':'Upload-only access.'}</p>}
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
    <div className={PUBLIC_CARD}>
      <div className="flex items-center gap-2"><FolderIcon icon={Lock} /><h1 className="min-w-0 flex-1 truncate">{name || 'Protected'}</h1></div>
      <p className={FROM}>This link is password-protected.</p>
      <form className="mt-[18px] flex flex-col gap-3" onSubmit={submit}>
        <Input type="password" placeholder="Password" autoFocus value={pw} onChange={(e) => setPw(e.target.value)} />
        {error ? <div className={errorBox}>{error}</div> : null}
        <Button variant="primary" size="lg" type="submit">Unlock</Button>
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
    <div className="mt-[18px] flex flex-col gap-2">
      {busy ? null : (
        <div
          className={dropzone(over)} tabIndex={0} role="button"
          onClick={choose}
          onKeyDown={(e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); void choose(); } }}
          onDragOver={(e) => { e.preventDefault(); setOver(true); }}
          onDragLeave={() => setOver(false)}
          onDrop={async (e) => { e.preventDefault(); setOver(false); void send(await filesFromDrop(e.dataTransfer)); }}
        >
          <strong className={DROPZONE_TITLE}>Add files to this folder</strong>
          <span>{info.max_file_size ? `Drop them here or click to choose. Up to ${fmtSize(info.max_file_size)} per file.` : 'Drop them here or click to choose.'}</span>
        </div>
      )}
      <PrivacyNote privacy={info.privacy} />
      {busy ? (
        <div className="flex flex-col gap-1.5">
          {failed.length ? (
            <>
              <div className={errorBox}>{failed.map((f, i) => <div key={i}>{f}</div>)}</div>
              <Button className="self-start" type="button" onClick={() => { setBusy(null); setFailed([]); done(); }}>Back to the folder</Button>
            </>
          ) : (
            <>
              <Progress className="h-1 rounded-[2px]" pct={(busy.loaded / busy.total) * 100} />
              <div className="text-sm text-fg-2">{`Uploading ${plural(busy.count, 'file')}: ${fmtSize(busy.loaded)} of ${fmtSize(busy.total)}`}</div>
            </>
          )}
        </div>
      ) : null}
    </div>
  );
}

