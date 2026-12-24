import { tr } from '@/lib/language';
import { useQuery } from '@tanstack/react-query';
import { Copy, Pencil, Trash2 } from 'lucide-react';
import { copyText, Empty, fail, FileIcon, FolderIcon, QrButton, useTitle } from '@/components/common';
import { confirmDialog } from '@/components/dialogs';
import { editShareDialog, shareMeta, shareUrl } from '@/components/share-dialog';
import { api } from '@/lib/api';
import { queries, refresh } from '@/lib/query';
import type { Share } from '@/lib/types';
import { Button, REVEAL } from '@/components/ui/button';
import { actionsCell, card, pageHead, table } from '@/lib/styles';

async function remove(s: Share) {
  if (!(await confirmDialog('Remove this link?', 'It will stop working immediately.', { label: 'Remove' }))) return;
  try { await api('DELETE', `/api/shares/${s.id}`); refresh(['shares']); } catch (e) { fail(e); }
}

function History({ share }: { share: Share }) {
  const days = Array.from({length: 30}, (_, i) => {
    const day = new Date(Date.now() - (29-i)*86400000).toISOString().slice(0,10);
    return { day, count: share.daily?.[day] || 0 };
  });
  const peak = Math.max(1, ...days.map(d => d.count));
  return <details className="mt-1 text-sm text-fg-2">
    <summary className="cursor-pointer">{days.reduce((sum,d) => sum+d.count,0)} downloads in 30 days</summary>
    <div className="mt-3 flex h-20 items-end gap-px">
      {days.map(({day,count}) => <div key={day} title={day + ' · ' + count} className="flex-1 rounded-t-sm bg-current" style={{height: count ? Math.max(3,100*count/peak)+'%' : 1}}><span className="sr-only">{day} · {count}</span></div>)}
    </div>
    <div className="flex justify-between text-xs"><span>{days[0].day}</span><span>Peak {peak === 1 && !days.some(d => d.count) ? 0 : peak} · UTC</span><span>Today</span></div>
  </details>;
}

export function SharesPage() {
  useTitle('Shared links');
  const { data: list, error } = useQuery(queries.shares('history=1'));
  const head = <div className={pageHead}><h1>{tr('Shared links')}</h1></div>;
  if (error) return <>{head}<div className={card}><Empty title="Couldn’t load links"><p>{error.message}</p></Empty></div></>;
  if (!list) return head;
  if (!list.length) {
    return <>{head}<div className={card}><Empty title="No shared links"><p>Share a file or folder to create one.</p></Empty></div></>;
  }
  return (
    <>
      {head}
      <div className={card}>
        <table className={table}>
          <tbody>
            {list.map((s) => (
              <tr key={s.id}>
                <td>
                  <div className="flex min-w-0 items-center gap-2.5">
                    {s.file_id ? <FileIcon name={s.target_name} /> : <FolderIcon />}
                    <div className="min-w-0 flex-1">
                      <div className="truncate">{s.target_name}</div>
                      <div className="truncate text-sm text-fg-3">{shareMeta(s)}</div><History share={s} />
                    </div>
                  </div>
                </td>
                <td className={actionsCell}>
                  <div className="flex items-center gap-0.5">
                    <Button variant="ghost" size="icon-sm" className={REVEAL} title="Copy link" onClick={() => copyText(shareUrl(s))}><Copy /></Button>
                    <Button variant="ghost" size="icon-sm" className={REVEAL} title="Edit link" onClick={() => editShareDialog(s)}><Pencil /></Button>
                    <QrButton url={shareUrl(s)} name={s.target_name} ghost reveal />
                    <Button variant="ghost" size="icon-sm" className={REVEAL} title="Remove link" onClick={() => remove(s)}><Trash2 /></Button>
                  </div>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </>
  );
}
