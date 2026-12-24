import { tr } from '@/lib/language';
import { useInfiniteQuery } from '@tanstack/react-query';
import { useState } from 'react';
import { saveBlob } from "@/lib/upload";
import { Empty, fail, useTitle } from '@/components/common';
import { api } from '@/lib/api';
import { fmtDate, fmtSize, plural, timeAgo } from '@/lib/format';
import { keys } from '@/lib/query';
import { useAppState } from '@/lib/store';
import type { ActivityEvent } from '@/lib/types';
import { cn } from '@/lib/utils';
import { Button } from '@/components/ui/button';
import { Input, Select } from '@/components/ui/input';
import { card, hideSm, numCell, pageHead, table } from '@/lib/styles';

// one line describing an event; the account it concerns is shown separately in the admin view
export function eventText(e: ActivityEvent): string {
  const d = e.detail || {};
  const t = e.target;
  const via = d.via ? ` over ${d.via}` : '';
  switch (e.kind) {
    case 'public_links_revoked': return `Revoked ${plural(d.shares, 'public share')} and disabled ${plural(d.drops, 'drop')}`;
    case 'login': return `Signed in${d.via ? ` with ${d.via}` : ''}${d.agent ? ` (${d.agent})` : ''}`;
    case 'login_failed': return d.reason === 'disabled' ? 'Sign-in refused: account disabled'
      : d.reason === 'totp' ? 'Failed sign-in: wrong two-factor code' : 'Failed sign-in: wrong password';
    case 'signup': return `Created an account${d.via ? ` with ${d.via}` : ''}`;
    case 'sso_linked': return `Linked a ${t} account${d.email ? ` (${d.email})` : ''}`;
    case 'sso_unlinked': return `Removed the linked ${t} account`;
    case 'password_changed': return 'Changed password';
    case 'session_revoked': return 'Signed out a device';
    case 'user_created': return `Created user ${t}`;
    case 'user_updated': return `Changed ${t}${d.changed?.length ? ': ' + d.changed.join(', ').replaceAll('_', ' ') : ''}`;
    case 'user_deleted': return `Deleted user ${t} and ${plural(d.files || 0, 'file')}`;
    case 'password_reset': return `Reset the password of ${t}`;
    case 'sessions_revoked': return `Signed out ${e.owner || 'a user'} on ${plural(d.count || 0, 'device')}`;
    case 'settings_updated': return d.section === 'sso' ? 'Changed single sign-on settings' : 'Changed server settings';
    case 'backup_settings_updated': return d.schedule === 'off' ? 'Turned off automatic backups' : `Set backups to run ${d.schedule === 'weekly' ? 'every week' : 'every day'}`;
    case 'backup_created': return `${d.auto ? 'Scheduled backup' : 'Backup'} saved: ${t} (${fmtSize(d.size || 0)})`;
    case 'backup_failed': return `${d.auto ? 'Scheduled backup' : 'Backup'} failed: ${d.error || 'unknown error'}`;
    case 'backup_downloaded': return `Downloaded backup ${t}`;
    case 'backup_deleted': return `Deleted backup ${t}`;
    case 'role_created': return `Created role ${t}`;
    case 'role_updated': return `Changed role ${t}`;
    case 'role_deleted': return `Deleted role ${t}`;
    case 'share_denied': return 'Access to a restricted share was denied';
    case 'share_password_failed': return 'Incorrect share password';
    case 'share_updated': return `Updated a share link for ${t}${Array.isArray(d.recipients) ? ' · ' + (d.recipients.join(', ') || 'Anyone with the link') : ''}`;
    case 'share_created': return `Created a share link for ${t}${d.log_downloads === false ? ' (downloads not logged)' : ''}`;
    case 'share_deleted': return `Removed the share link for ${t}`;
    case 'share_download': return `${t} downloaded through the link to ${d.link || t}${d.agent ? ` (${d.agent})` : ''}`;
    case 'share_upload': return `${plural(d.files || 0, 'file')} (${fmtSize(d.size || 0)}) uploaded through the link to ${t}`;
    case 'drop_created': return `Created drop ${t}`;
    case 'drop_deleted': return `Deleted drop ${t}`;
    case 'drop_upload': return `${d.from || 'Someone'} sent ${plural(d.files || 0, 'file')} (${fmtSize(d.size || 0)}) to ${t}`;
    case 'webhook_failed': return `Webhook for ${t} failed: ${d.error || 'no response'}`;
    case 'upload': return d.files === 1 && d.name
      ? `Uploaded ${d.name} (${fmtSize(d.size || 0)}) to ${d.to || t}`
      : `Uploaded ${plural(d.files || 0, 'file')} (${fmtSize(d.size || 0)}) to ${d.to || t}`;
    case 'file_uploaded': return `Uploaded ${t} (${fmtSize(d.size || 0)})${via}`;
    case 'file_downloaded': return `Downloaded ${t}${d.size != null ? ` (${fmtSize(d.size)})` : ''}${via}`;
    case 'folder_downloaded': return `Downloaded folder ${t} as a zip (${plural(d.files || 0, 'file')})`;
    case 'file_cleaned': return `Removed location and camera details from ${t}`;
    case 'selection_downloaded': return `Downloaded ${plural(d.items || 0, 'selected item')} as a zip (${plural(d.files || 0, 'file')})`;
    case 'folder_created': return `Created folder ${t}${via}`;
    case 'file_renamed': case 'folder_renamed': return `Renamed ${d.from_name || 'an item'} to ${t}${via}`;
    case 'file_moved': case 'folder_moved': return `Moved ${d.from_name ? `${d.from_name} (now ${t})` : t} to ${d.to || 'another folder'}${via}`;
    case 'file_deleted': return `Deleted ${t}${via}`;
    case 'folder_deleted': return `Deleted folder ${t} with ${plural(d.files || 0, 'file')}${via}`;
    case 'totp_enabled': return 'Turned on two-factor sign-in';
    case 'totp_disabled': return 'Turned off two-factor sign-in';
    case 'totp_reset': return `Turned off two-factor sign-in for ${t}`;
    case 'recovery_code_used': return `Signed in with a recovery code (${plural(d.left ?? 0, 'code')} left)`;
    case 'webdav_login_failed': return `Failed WebDAV sign-in${d.agent ? ` (${d.agent})` : ''}`;
    case 'app_password_created': return `Created WebDAV password “${t}”`;
    case 'app_password_deleted': return `Removed WebDAV password “${t}”`;
    default: return `${e.kind.replaceAll('_', ' ')}${t ? ': ' + t : ''}`;
  }
}

const FILTERS: [string, string][] = [
  ['', 'Everything'],
  ['file_down,folder_down,share_down,selection_down', 'Downloads'],
  ['upload,file_upl,share_upl,drop_upl', 'Uploads'],
  ['upload,file_,folder_,selection_', 'Files and folders'],
  ['login', 'Sign-ins'],
  ['login_failed,webdav_login_failed,share_denied,share_password_failed', 'Security failures'],
  ['session', 'Sessions'],
  ['public_links_revoked', 'Emergency revocations'],
  ['share', 'Share links'],
  ['drop', 'Drops'],
  ['user', 'User changes'],
];
const PAGE = 50;

// activity table with a kind filter and "load older"; admins also see who and which account
export function ActivityView({ endpoint, admin = false }: { endpoint: string; admin?: boolean }) {
  const { activityKeep } = useAppState();
  const [kind, setKind] = useState('');
  const [filters, setFilters] = useState({ account: '', ip: '', target: '', from: '', until: '' });
  const [exporting, setExporting] = useState(false);
  const params = new URLSearchParams({ kind });
  for (const [key, value] of Object.entries(filters)) {
    if (!value) continue;
    if (key === 'from' || key === 'until') {
      const date = new Date(value + 'T00:00:00');
      if (key === 'until') date.setDate(date.getDate() + 1);
      params.set(key, String(date.getTime() / 1000));
    } else params.set(key, value);
  }
  async function load(before: number, limit: number) {
    const p = new URLSearchParams(params);
    p.set('limit', String(limit));
    if (before) p.set('before', String(before));
    return api<ActivityEvent[]>('GET', endpoint + (endpoint.includes('?') ? '&' : '?') + p);
  }
  async function download() {
    setExporting(true);
    try {
      const chunks: string[] = [];
      let cursor = 0;
      for (;;) {
        const batch = await load(cursor, 200);
        if (!batch.length) break;
        chunks.push(JSON.stringify(batch).slice(1, -1));
        if (batch.length < 200) break;
        cursor = batch[batch.length - 1].id;
      }
      saveBlob(new Blob(['[', chunks.join(','), ']'], {type: 'application/json'}), 'activity.json');
    } catch (e) { fail(e); } finally { setExporting(false); }
  }
  const q = useInfiniteQuery({
    queryKey: keys.activity(endpoint, params.toString()),
    initialPageParam: 0,
    queryFn: ({ pageParam }) => load(pageParam, PAGE),
    getNextPageParam: (last) => (last.length < PAGE ? undefined : last[last.length - 1].id),
  });
  const events = q.data?.pages.flat() ?? [];
  const who = (e: ActivityEvent) => e.actor || (e.actor_id ? 'deleted user' : 'visitor');
  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center gap-2">
        <Button disabled={exporting || !events.length} onClick={download}>{exporting ? 'Exporting…' : 'Export JSON'}</Button>
        <Select auto value={kind} onChange={(e) => setKind(e.target.value)}>
          {FILTERS.filter(([k]) => admin || k !== 'user').map(([v, l]) => <option key={v} value={v}>{l}</option>)}
        </Select>
        <span className="min-w-0 flex-1" />
        <span className="text-sm text-fg-3">{`Kept for ${plural(activityKeep.n, activityKeep.unit)}`}</span>
      </div>
      <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-5">
        {([['account','Username'], ['target','Target contains'], ['ip','IP address'], ['from','From'], ['until','Through']] as const).map(([field,label]) =>
          <label key={field} className="grid min-w-0 gap-1 text-sm">{label}
            <Input type={field === 'from' || field === 'until' ? 'date' : 'search'} value={filters[field]} onChange={e => setFilters({...filters, [field]: e.target.value})} />
          </label>)}
      </div>
      <div className={card}>
        <table className={table}>
          <thead>
            <tr>
              <th className={numCell}>When</th>
              {admin ? <th className={hideSm}>By</th> : null}
              <th>What</th>
              {admin ? <th className={hideSm}>Account</th> : null}
              <th className={hideSm}>Address</th>
            </tr>
          </thead>
          <tbody>
            {events.map((e) => (
              <tr key={e.id}>
                <td className={numCell} title={fmtDate(e.at)}>{timeAgo(e.at)}</td>
                {admin ? <td className={hideSm}>{who(e)}</td> : null}
                <td className={cn(e.kind.endsWith('_failed') && 'text-warn')}>{eventText(e)}</td>
                {admin ? <td className={cn(hideSm, 'text-fg-2')}>{e.owner && e.owner !== e.actor ? e.owner : ''}</td> : null}
                <td className={cn(hideSm, 'font-mono text-sm text-fg-3')}>{e.ip}</td>
              </tr>
            ))}
            {q.isError ? <tr><td colSpan={5}><Empty><p>{q.error.message}</p></Empty></td></tr> : null}
            {q.isSuccess && !events.length ? <tr><td colSpan={5}><Empty><p>Nothing recorded yet.</p></Empty></td></tr> : null}
          </tbody>
        </table>
      </div>
      {q.hasNextPage ? <div><Button type="button" disabled={q.isFetchingNextPage} onClick={() => q.fetchNextPage()}>Load older</Button></div> : null}
    </div>
  );
}

export function ActivityPage() {
  useTitle('Activity');
  return (
    <>
      <div className={pageHead}><h1>{tr('Activity')}</h1></div>
      <ActivityView endpoint="/api/activity" />
    </>
  );
}
