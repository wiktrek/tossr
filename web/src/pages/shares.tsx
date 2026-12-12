import { useQuery } from '@tanstack/react-query';
import { Copy, Trash2 } from 'lucide-react';
import { copyText, Empty, fail, FileIcon, FolderIcon, QrButton, useTitle } from '@/components/common';
import { confirmDialog } from '@/components/dialogs';
import { shareMeta, shareUrl } from '@/components/share-dialog';
import { api } from '@/lib/api';
import { queries, refresh } from '@/lib/query';
import type { Share } from '@/lib/types';

async function remove(s: Share) {
  if (!(await confirmDialog('Remove this link?', 'It will stop working immediately.', { label: 'Remove' }))) return;
  try { await api('DELETE', `/api/shares/${s.id}`); refresh(['shares']); } catch (e) { fail(e); }
}

export function SharesPage() {
  useTitle('Shared links');
  const { data: list, error } = useQuery(queries.shares());
  const head = <div className="page-head"><h1>Shared links</h1></div>;
  if (error) return <>{head}<div className="card"><Empty title="Couldn’t load links"><p>{error.message}</p></Empty></div></>;
  if (!list) return head;
  if (!list.length) {
    return <>{head}<div className="card"><Empty title="No shared links"><p>Links you create from the Files page show up here.</p></Empty></div></>;
  }
  return (
    <>
      {head}
      <div className="card">
        <table className="table">
          <tbody>
            {list.map((s) => (
              <tr key={s.id}>
                <td>
                  <div className="fname">
                    {s.file_id ? <FileIcon name={s.target_name} /> : <FolderIcon />}
                    <div style={{ minWidth: 0 }}>
                      <div className="label">{s.target_name}</div>
                      <div className="small faint ellipsis">{shareMeta(s)}</div>
                    </div>
                  </div>
                </td>
                <td className="actions">
                  <div className="row" style={{ gap: 2 }}>
                    <button className="btn ghost icon sm" title="Copy link" onClick={() => copyText(shareUrl(s))}><Copy /></button>
                    <QrButton url={shareUrl(s)} name={s.target_name} className="btn ghost icon sm" />
                    <button className="btn ghost icon sm" title="Remove link" onClick={() => remove(s)}><Trash2 /></button>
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
