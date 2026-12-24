import { lazy, Suspense, useEffect, type ComponentType, type ReactNode } from 'react';
import { Toaster } from '@/components/ui/sonner';
import { DialogHost, preloadModal } from '@/components/dialogs';
import { Shell } from '@/components/shell';
import { UploadPanel } from '@/components/uploads';
import { queryClient } from '@/lib/query';
import { navigate, setPrefetcher, usePath } from '@/lib/router';
import { useAppState } from '@/lib/store';
import { loaders, matchRoute, preloadAppPages, prefetchPath } from './routes';

setPrefetcher((path) => prefetchPath(path, queryClient));

const page = <K extends keyof typeof loaders, E extends string>(key: K, name: E) =>
  lazy(() => loaders[key]().then((m) => ({ default: (m as unknown as Record<E, ComponentType<any>>)[name] })));

const AuthPage = page('auth', 'AuthPage');
const ForcedPasswordPage = page('auth', 'ForcedPasswordPage');
const FilesPage = page('files', 'FilesPage');
const SmartFolderPage = page('smart', 'SmartFolderPage');
const DropsPage = page('drops', 'DropsPage');
const DropDetailPage = page('drops', 'DropDetailPage');
const IncomingPage = page('incoming', 'IncomingPage');
const DevicesPage = page('devices', 'DevicesPage');
const SendPage = page('send', 'SendPage');
const SharesPage = page('shares', 'SharesPage');
const ActivityPage = page('activity', 'ActivityPage');
const FactorGate = page('settings', 'FactorGate');
const SettingsPage = page('settings', 'SettingsPage');
const AdminPage = page('admin', 'AdminPage');
const ReceiptPage = page('publicDrop', 'ReceiptPage');
const PublicDropPage = page('publicDrop', 'PublicDropPage');
const PublicSharePage = page('publicShare', 'PublicSharePage');

function Redirect({ to }: { to: string }) {
  useEffect(() => { navigate(to, true); }, [to]);
  return null;
}

function Routed() {
  const path = usePath();
  const { user, setupNeeded } = useAppState();
  const signedIn = !!user;
  useEffect(() => { if (signedIn) preloadAppPages(); }, [signedIn]);

  const hit = matchRoute(path);
  if (!hit) return <Redirect to="/" />;
  const [r, m] = hit;

  if (r.kind === 'public') {
    if (r.page === 'devices') return <Suspense fallback={null}><DevicesPage guest /></Suspense>;
    const id = decodeURIComponent(m[1]);
    if (path.startsWith("/receipt/")) return <Suspense fallback={null}><ReceiptPage id={id} /></Suspense>;
    const content = r.page === 'publicDrop' ? <PublicDropPage key={id} slug={id} /> : <PublicSharePage key={id} token={id} />;
    return <Suspense fallback={null}>{content}</Suspense>;
  }
  if (setupNeeded && path !== '/setup') return <Redirect to="/setup" />;
  if (r.kind === 'auth') {
    if (user) return <Redirect to="/" />;
    return <Suspense fallback={null}><AuthPage key={m[1]} mode={m[1]} /></Suspense>;
  }
  if (!user) return <Redirect to="/login" />;
  if (user.mfa && (!user.must_change_password || user.mfa === 'verify')) return <Suspense fallback={null}><FactorGate mode={user.mfa} /></Suspense>;
  if (user.must_change_password && r.kind !== 'pending') return <Redirect to="/change-password" />;
  if (r.kind === 'pending') {
    return user.must_change_password ? <Suspense fallback={null}><ForcedPasswordPage /></Suspense> : <Redirect to="/" />;
  }
  if (r.kind === 'admin' && !user.is_admin) return <Redirect to="/" />;

  let content: ReactNode;
  switch (r.page) {
    case 'files': content = <FilesPage key={m[1] || ''} folderId={m[1] || ''} />; break;
    case 'smart': content = <SmartFolderPage key={m[1]} id={m[1]} />; break;
    case 'drops': content = m[1] ? <DropDetailPage key={m[1]} id={m[1]} /> : <DropsPage />; break;
    case 'incoming': content = <IncomingPage />; break;
    case 'devices': content = <DevicesPage />; break;
    case 'send': content = <SendPage />; break;
    case 'shares': content = <SharesPage />; break;
    case 'activity': content = <ActivityPage />; break;
    case 'settings': content = <SettingsPage />; break;
    case 'admin': content = <AdminPage tab={m[1] || 'users'} />; break;
  }
  return (
    <Shell path={path}>
      <Suspense fallback={<div className="min-h-[50vh]" />}>{content}</Suspense>
    </Shell>
  );
}

export function App() {
  useEffect(() => {
    const idle = window.requestIdleCallback || ((cb: () => void) => setTimeout(cb, 1500));
    idle(preloadModal);
  }, []);
  return (
    <>
      <Routed />
      <DialogHost />
      <UploadPanel />
      <Toaster />
    </>
  );
}
