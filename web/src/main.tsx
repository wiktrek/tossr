import { QueryClientProvider } from '@tanstack/react-query';
import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { App } from './app';
import { loaders, matchRoute } from './routes';
import { errorMessage } from './lib/api';
import { loadStatus, queryClient } from './lib/query';
import { getState } from './lib/store';
import './styles.css';

const root = createRoot(document.getElementById('app')!);

// Start the status request and the current page's code together, before React renders.
const hit = matchRoute(location.pathname);
if (hit) void loaders[hit[0].page]().catch(() => {});

loadStatus().then(
  () => {
    // Start data while the route chunk loads. React Query shares the in-flight request.
    const { user, setupNeeded } = getState();
    if (hit && user && !setupNeeded && !user.mfa && !user.must_change_password) {
      const [route, match] = hit;
      if (route.kind === 'app' || (route.kind === 'admin' && user.is_admin)) route.data?.(match, queryClient);
    }
    root.render(
      <StrictMode>
        <QueryClientProvider client={queryClient}>
          <App />
        </QueryClientProvider>
      </StrictMode>,
    );
  },
  (e) => root.render(
    <div className="grid min-h-screen place-items-center p-5"><div className="w-full max-w-[360px] rounded-md border bg-surface p-6"><h2>Can’t reach the server</h2><p className="text-fg-2">{errorMessage(e)}</p></div></div>,
  ),
);
if ('serviceWorker' in navigator) void navigator.serviceWorker.register('/sw.js').catch(console.warn);
