import { QueryClientProvider } from '@tanstack/react-query';
import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { App } from './app';
import { loaders, matchRoute } from './routes';
import { errorMessage } from './lib/api';
import { loadStatus, queryClient } from './lib/query';
import './styles.css';

const root = createRoot(document.getElementById('app')!);

// Start the status request and the current page's code together, before React renders.
const hit = matchRoute(location.pathname);
if (hit) void loaders[hit[0].page]().catch(() => {});

loadStatus().then(
  () => root.render(
    <StrictMode>
      <QueryClientProvider client={queryClient}>
        <App />
      </QueryClientProvider>
    </StrictMode>,
  ),
  (e) => root.render(
    <div className="auth"><div className="card"><h2>Can’t reach the server</h2><p className="muted">{errorMessage(e)}</p></div></div>,
  ),
);
