import { useQuery } from '@tanstack/react-query';
import { DatabaseBackup, Download, HardDrive, Trash2 } from 'lucide-react';
import { useEffect, useRef, useState, type FormEvent, type ReactNode } from 'react';
import { Empty, fail, Field, Meter, Stat, STATS, toast } from '@/components/common';
import { Button } from '@/components/ui/button';
import { Input, Select } from '@/components/ui/input';
import { card, grid2, notice, noticeSmall, pageLoading } from '@/lib/styles';
import { cn } from '@/lib/utils';
import { confirmDialog } from '@/components/dialogs';
import { api } from '@/lib/api';
import { fmtDate, fmtSize, plural, timeAgo } from '@/lib/format';
import { keys, queries, refresh } from '@/lib/query';
import type { BackupFile, BackupSchedule, BackupsResponse } from '@/lib/types';
import { ItemRow, Section } from './settings';

const download = (url: string) => { location.href = url; };
const hourLabel = (h: number) => new Date(2000, 0, 1, h).toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' });

export function BackupsView() {
  const q = useQuery({ ...queries.adminBackups(), refetchInterval: (query) => (query.state.data?.running ? 1000 : false) });
  // when a running backup finishes, tell the admin and refresh the security checks
  const wasRunning = useRef(false);
  const data = q.data;
  useEffect(() => {
    if (!data) return;
    if (wasRunning.current && !data.running) {
      if (data.last?.error) toast.error(`Backup failed: ${data.last.error}`);
      else toast('Backup finished');
      refresh(keys.adminSecurity);
    }
    wasRunning.current = data.running;
  }, [data]);

  if (q.error) return <div className={card}><Empty title="Couldn’t load backups"><p>{q.error.message}</p></Empty></div>;
  if (!data) return <div className={pageLoading} />;
  return <Backups key={JSON.stringify(data.settings)} data={data} />;
}

function Backups({ data }: { data: BackupsResponse }) {
  const [f, setF] = useState({ ...data.settings, keep: String(data.settings.keep) });
  const set = <K extends keyof typeof f>(k: K) => (v: (typeof f)[K]) => setF((cur) => ({ ...cur, [k]: v }));
  const stored = data.backups.reduce((n, b) => n + b.size, 0);
  const last = data.last;
  const stat = (k: string, v: ReactNode) => <Stat label={k}>{v}</Stat>;

  async function save(e: FormEvent) {
    e.preventDefault();
    try {
      await api('PUT', '/api/admin/backups/settings', { schedule: f.schedule, hour: +f.hour, keep: +f.keep || 7, full: f.full });
      toast(f.schedule === 'off' ? 'Automatic backups turned off' : 'Saved');
      refresh(keys.adminBackups, keys.adminSecurity);
    } catch (ex) { fail(ex); }
  }

  async function backupNow() {
    try {
      await api('POST', '/api/admin/backups', { full: f.full });
      toast('Backup started');
      refresh(keys.adminBackups);
    } catch (ex) { fail(ex); }
  }

  async function remove(b: BackupFile) {
    if (!(await confirmDialog(`Delete ${b.name}?`, 'The backup file is removed from the server.'))) return;
    try { await api('DELETE', `/api/admin/backups/${b.name}`); toast('Backup deleted'); refresh(keys.adminBackups); } catch (ex) { fail(ex); }
  }

  const pct = data.progress.total ? Math.round((data.progress.done / data.progress.total) * 100) : 0;
  const tooBig = data.free !== undefined && data.free < data.estimate_full * 1.05;

  return (
    <div className="flex flex-col gap-4">
      <div className={cn(card, STATS)}>
        {stat('Last backup', data.last_ok ? timeAgo(data.last_ok) : 'never')}
        {stat('Next backup', data.settings.schedule === 'off' ? 'not scheduled' : data.next_at ? fmtDate(data.next_at) : '-')}
        {stat('Saved', <>{data.backups.length}{stored ? <small>{` · ${fmtSize(stored)}`}</small> : null}</>)}
        {data.free !== undefined ? stat('Free in backup folder', fmtSize(data.free)) : null}
      </div>

      {data.running ? (
        <div className={cn(card, 'p-4')}>
          <div className="flex items-center gap-2"><DatabaseBackup /><b className="min-w-0 flex-1">{data.running_full ? 'Backing up the database and files…' : 'Backing up the database…'}</b>
            {data.progress.total ? <span className="text-sm text-fg-2">{`${data.progress.done} / ${data.progress.total} files`}</span> : null}
          </div>
          {data.running_full ? <Meter pct={pct} warn={false} className="mt-2.5" /> : null}
        </div>
      ) : last?.error ? (
        <div className={notice}><b>{`The last backup (${timeAgo(last.at)}) failed: `}</b>{last.error}</div>
      ) : null}

      <form onSubmit={save}>
        <Section
          title="Automatic backups"
          desc={<>Backups are saved on the server in <span className="font-mono text-sm">{data.dir}</span>. The oldest are deleted once there are more than you want to keep. Change the folder with <span className="font-mono text-sm">TOSSR_BACKUP_DIR</span>.</>}
        >
          <div className={grid2}>
            <Field label="Back up">
              <Select value={f.schedule} onChange={(e) => set('schedule')(e.target.value as BackupSchedule)}>
                <option value="off">Never (off)</option>
                <option value="daily">Every day</option>
                <option value="weekly">Every week</option>
              </Select>
            </Field>
            <Field label="At">
              <Select value={f.hour} disabled={f.schedule === 'off'} onChange={(e) => set('hour')(+e.target.value)}>
                {Array.from({ length: 24 }, (_, h) => <option key={h} value={h}>{hourLabel(h)}</option>)}
              </Select>
            </Field>
            <Field label="Keep the last">
              <div className="flex items-center gap-2">
                <Input type="number" min="1" max="100" value={f.keep} onChange={(e) => set('keep')(e.target.value)} />
                <span className="text-sm text-fg-2">backups</span>
              </div>
            </Field>
          </div>
          <div className="flex flex-col gap-1.5">
            <label className="flex items-center gap-2">
              <input type="radio" name="full" checked={!f.full} onChange={() => set('full')(false)} />
              <span>{'Database only '}<span className="text-sm text-fg-2">{`(about ${fmtSize(data.estimate_db)}): accounts, folders, links, settings`}</span></span>
            </label>
            <label className="flex items-center gap-2">
              <input type="radio" name="full" checked={f.full} onChange={() => set('full')(true)} />
              <span>{'Database and files '}<span className="text-sm text-fg-2">{`(about ${fmtSize(data.estimate_full)} each)`}</span></span>
            </label>
          </div>
          {f.full && tooBig ? <div className={noticeSmall}>{`There is only ${fmtSize(data.free)} free in the backup folder, not enough for a full backup.`}</div> : null}
          {f.full && data.same_disk ? (
            <p className="text-sm text-fg-2">The backup folder is on the same disk as your files, so a disk failure would take both. Point <span className="font-mono text-sm">TOSSR_BACKUP_DIR</span> at another disk, or download backups below and keep them elsewhere.</p>
          ) : null}
          <div className="flex flex-wrap items-center gap-2">
            <Button variant="primary" type="submit">Save</Button>
            <Button type="button" disabled={data.running} onClick={backupNow}><DatabaseBackup />Back up now</Button>
          </div>
        </Section>
      </form>

      <Section title="Download a backup" desc="Make a fresh backup and save it on this computer. Nothing is kept on the server.">
        <div className="flex flex-wrap items-center gap-2">
          <Button type="button" onClick={() => download('/api/admin/backups/download')}><Download />Database <span className="text-fg-3">{fmtSize(data.estimate_db)}</span></Button>
          <Button type="button" onClick={() => download('/api/admin/backups/download?full=1')}><HardDrive />Database and files <span className="text-fg-3">{fmtSize(data.estimate_full)}</span></Button>
        </div>
      </Section>

      <Section title="Encryption key" desc="Files in a backup are encrypted. Without the key they can't be restored.">
        {data.key_in_data ? (
          <p className="text-sm">The key is in <span className="font-mono text-sm">{data.key_path}</span>. It is not included in backups. Copy it somewhere safe and keep it apart from the backups.</p>
        ) : (
          <p className="text-sm">The key comes from <span className="font-mono text-sm">TOSSR_ENCRYPTION_KEY</span> and is not included in backups. Make sure you have a copy of it.</p>
        )}
      </Section>

      <Section title="Saved backups">
        {data.backups.length ? (
          <div>
            {data.backups.map((b) => (
              <ItemRow
                key={b.name} icon={b.full ? HardDrive : DatabaseBackup} title={b.name} titleClassName="truncate font-mono text-sm"
                meta={`${b.full ? 'Database and files' : 'Database only'} · ${fmtSize(b.size)} · ${fmtDate(b.created_at)}`}
              >
                <Button size="sm" type="button" onClick={() => download(`/api/admin/backups/${b.name}`)}><Download />Download</Button>
                <Button size="icon-sm" type="button" title="Delete" aria-label="Delete" onClick={() => remove(b)}><Trash2 /></Button>
              </ItemRow>
            ))}
          </div>
        ) : <p className="text-sm text-fg-2">No backups yet.</p>}
        {last && !last.error && last.missing ? <p className="text-sm text-fg-2">{`The last backup skipped ${plural(last.missing, 'file')} with no stored content. Run tossr verify to check.`}</p> : null}
      </Section>

      <Section title="Restoring" desc="Stop tossr first, then put the backup back in place.">
        <div className="rounded-md border bg-surface-2 p-4 font-mono text-sm whitespace-pre-wrap">
          {'# database only\nrm -f <data>/tossr.db-wal <data>/tossr.db-shm\ncp tossr-….db <data>/tossr.db\n\n# database and files\ntar xf tossr-….tar -C /srv/tossr   # creates data/ and storage/\ncp master.key /srv/tossr/data/      # skip if you use TOSSR_ENCRYPTION_KEY'}
        </div>
      </Section>
    </div>
  );
}
