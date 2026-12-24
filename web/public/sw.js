// Uploaded files and authenticated responses must never enter the offline cache.
self.addEventListener('fetch', event => {
  if (event.request.mode === 'navigate') event.respondWith(fetch(event.request).catch(() =>
    new Response('Tossr is offline. Reconnect and reload. / Brak połączenia. Odśwież stronę po połączeniu.', {
      headers: {'Content-Type':'text/plain; charset=utf-8'}
    })));
});
