import { useQuery } from '@tanstack/react-query';
import { Copy, Trash2 } from 'lucide-react';
import { copyText, Empty, fail, FileIcon, FolderIcon, QrButton, useTitle } from '@/components/common';
import { confirmDialog } from '@/components/dialogs';
import { shareMeta, shareUrl } from '@/components/share-dialog';
import { api } from '@/lib/api';
import { queries, refresh } from '@/lib/query';
import type { Share } from '@/lib/types';
import { Button, REVEAL } from '@/components/ui/button';
import { actionsCell, card, pageHead, table } from '@/lib/styles';

async function remove(s: Share) {
  if (!(await confirmDialog('Remove this link?', 'It will stop working immediately.', { label: 'Remove' }))) return;
  try { await api('DELETE', `/api/shares/${s.id}`); refresh(['shares']); } catch (e) { fail(e); }
}

export function SharesPage() {
  useTitle('Shared links');
  const { data: list, error } = useQuery(queries.shares());
  const head = <div className={pageHead}><h1>Shared links</h1></div>;
  if (error) return <>{head}<div className={card}><Empty title="Couldn’t load links"><p>{error.message}</p></Empty></div></>;
  if (!list) return head;
  if (!list.length) {
    return <>{head}<div className={card}><Empty title="No shared links"><p>Links you create from the Files page show up here.</p></Empty></div></>;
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
                    <div className="min-w-0">
                      <div className="truncate">{s.target_name}</div>
                      <div className="truncate text-sm text-fg-3">{shareMeta(s)}</div>
                    </div>
                  </div>
                </td>
                <td className={actionsCell}>
                  <div className="flex items-center gap-0.5">
                    <Button variant="ghost" size="icon-sm" className={REVEAL} title="Copy link" onClick={() => copyText(shareUrl(s))}><Copy /></Button>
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
