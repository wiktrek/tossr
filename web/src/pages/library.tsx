import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Modal, openDialog, confirmDialog, inputDialog } from '@/components/dialogs';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { fail, toast } from '@/components/common';
import { can, getState } from '@/lib/store';
import { api } from '@/lib/api';
import { refresh, refreshUsage } from '@/lib/query';
import { fmtDate, fmtSize } from '@/lib/format';
import { navigate } from '@/lib/router';

type Row = {
  id?: string;
  name: string;
  size?: number;
  folder?: number;
  group?: string;
  at?: number;
  entry?: number;
  parent?: string;
};
type Item = { id: string; name: string };
const tabs = {
  favorites: 'Favorites & pins',
  recent: 'Recent',
  trash: 'Recycle bin',
  duplicates: 'Duplicates',
  files: 'Largest files',
  folders: 'Largest folders',
  users: 'Largest users',
  content: 'Search contents',
};
const request = (action: string, id?: string, text?: string, days?: number) =>
  api('POST', '/api/library', { action, id, text, days });
export async function star(id: string, folder = false) {
  try {
    await request(folder ? 'pin' : 'favorite', id);
    toast(folder ? 'Pinned folders updated' : 'Favorites updated');
  } catch (e) {
    fail(e);
  }
}
export function library(item?: Item, archive = false) {
  openDialog((close) => <Library close={close} item={item} archive={archive} />);
}

function Library({ close, item, archive }: { close: () => void; item?: Item; archive: boolean }) {
  const [tab, setTab] = useState(item ? (archive ? 'archive' : 'details') : 'favorites');
  const [text, setText] = useState('');
  const [search, setSearch] = useState('');
  const url = '/api/archive/' + item?.id;
  const settings = useQuery({
    staleTime: 0,
    queryKey: ['library', 'settings'],
    queryFn: async () => (await request('settings'))[0].days as number,
    enabled: tab === 'trash',
  });
  const { data, error, isFetching, refetch } = useQuery<Row[]>({
    staleTime: 0,
    queryKey: ['library', tab, item?.id, search],
    queryFn: () => (archive ? api('GET', url) : request(tab, item?.id, search)),
    enabled: tab !== 'content' || !!search,
    retry: false,
  });
  async function run(action: string, row?: Row) {
    try {
      const id = row?.id ?? item?.id;
      if (action === 'purge' && !(await confirmDialog('Delete permanently?', row!.name))) return;
      if (action === 'clear') {
        if (!(await confirmDialog('Clear description?', item!.name))) return;
        await request('describe', id, '');
      } else if (action === 'delete') {
        if (!(await confirmDialog('Move to recycle bin?', row!.name))) return;
        await api('DELETE', '/api/files/' + id);
      } else if (action === 'days') {
        const value = await inputDialog(
          'Automatic deletion',
          'Days in recycle bin (0 disables expiry, maximum 3650)',
          String(settings.data),
        );
        if (!value) return;
        if (!/^\d+$/.test(value)) throw Error('Enter whole days');
        await request(action, undefined, undefined, Number(value));
        void settings.refetch();
      } else if (action === 'describe' || action === 'comment') {
        const value = await inputDialog(
          action === 'describe' ? 'File description' : 'Add comment',
          item!.name,
          action === 'describe' ? (data?.find((x) => x.at === 0)?.name ?? '') : '',
        );
        if (value == null || (!value && action === 'comment')) return;
        await request(action, id, value);
      } else await request(action, id);
      void refetch();
      refresh(['folder'], ['search'], ['tree'], ['smart'], ['shares']);
      void refreshUsage();
    } catch (e) {
      fail(e);
    }
  }
  function submitSearch() {
    const phrase = text.trim();
    if (phrase && phrase === search) void refetch();
    else setSearch(phrase);
  }
  return (
    <Modal title={item?.name ?? 'File tools'} close={close} size="wide">
      {!item && (
        <div className="mb-4 flex flex-wrap gap-1">
          {Object.entries(tabs).map(([key, label]) =>
            key === 'users' && !getState().user?.is_admin ? null : (
              <Button
                type="button"
                key={key}
                size="sm"
                variant={key === tab ? 'primary' : 'ghost'}
                onClick={() => setTab(key)}
              >
                {label}
              </Button>
            ),
          )}
        </div>
      )}
      {tab === 'trash' && (
        <div>
          {settings.error && <p>{settings.error.message}</p>}Items count toward quota.{' '}
          {settings.data === 0
            ? 'Expiry disabled.'
            : settings.data != null
              ? 'Deleted after ' + settings.data + ' days.'
              : ''}{' '}
          {can('delete') && (
            <Button type="button" disabled={settings.data == null} size="sm" onClick={() => run('days')}>
              Set retention
            </Button>
          )}
        </div>
      )}
      {tab === 'details' && can('organize') && (
        <div className="flex gap-2">
          <Button type="button" onClick={() => run('describe')}>
            Edit description
          </Button>
          {data?.some((row) => row.at === 0) && (
            <Button type="button" onClick={() => run('clear')}>
              Clear description
            </Button>
          )}
          <Button type="button" onClick={() => run('comment')}>
            Add comment
          </Button>
        </div>
      )}
      {tab === 'content' && (
        <div>
          Search text, Markdown, JSON and XML files.
          <div className="my-2 flex gap-2">
            <Input
              value={text}
              onChange={(e) => setText(e.target.value)}
              placeholder="Word or phrase"
              onKeyDown={(e) => {
                if (e.key === 'Enter') {
                  e.preventDefault();
                  submitSearch();
                }
              }}
            />
            <Button type="button" onClick={() => submitSearch()}>
              Search
            </Button>
          </div>
        </div>
      )}
      {tab === 'duplicates' && (
        <p>Files grouped by identical contents. Open the location before removing a copy.</p>
      )}
      {isFetching ? (
        <p>Loading…</p>
      ) : error ? (
        <p>{error.message}</p>
      ) : data?.length === 0 ? (
        <p className="py-4 text-fg-3">No results</p>
      ) : (
        data?.map((row, i) => (
          <div key={i}>
            {row.group && row.group !== data[i - 1]?.group && (
              <div className="mt-4 font-semibold">Identical copies · {row.group}</div>
            )}
            <div className="flex flex-wrap items-center gap-2 border-b py-3">
              <div className="min-w-32 flex-1 wrap-anywhere">
                {row.entry != null ? (
                  <a href={url + '?entry=' + row.entry}>{row.name}</a>
                ) : row.folder ? (
                  <button
                    type="button"
                    onClick={() => {
                      close();
                      navigate('/folder/' + row.id);
                    }}
                  >
                    Folder · {row.name}
                  </button>
                ) : row.id && tab !== 'trash' ? (
                  <a href={'/api/files/' + row.id + '/download'}>{row.name}</a>
                ) : (
                  <span className="whitespace-pre-wrap">
                    {tab === 'details' && !row.at ? 'Description · ' : ''}
                    {row.name}
                  </span>
                )}
                {!!row.at && tab !== 'favorites' && (
                  <div className="text-sm text-fg-3">{fmtDate(row.at)}</div>
                )}
              </div>
              {row.size != null && !(row.folder && tab === 'favorites') && fmtSize(row.size)}
              {tab === 'favorites' && can('organize') && (
                <Button type="button" size="sm" onClick={() => run(row.folder ? 'pin' : 'favorite', row)}>
                  Remove
                </Button>
              )}
              {tab === 'duplicates' && (
                <>
                  <Button
                    type="button"
                    size="sm"
                    onClick={() => {
                      close();
                      navigate(row.parent ? '/folder/' + row.parent : '/');
                    }}
                  >
                    Location
                  </Button>
                  {can('delete') && (
                    <Button type="button" size="sm" onClick={() => run('delete', row)}>
                      Recycle
                    </Button>
                  )}
                </>
              )}
              {tab === 'trash' && can('delete') && (
                <>
                  {can('organize') && (
                    <Button type="button" size="sm" onClick={() => run('restore', row)}>
                      Restore
                    </Button>
                  )}
                  <Button type="button" size="sm" variant="danger" onClick={() => run('purge', row)}>
                    Delete forever
                  </Button>
                </>
              )}
            </div>
          </div>
        ))
      )}
    </Modal>
  );
}
