self.addEventListener('push', (event) => {
  let data = { title: 'Pi Sandbox', body: 'Agent status updated', url: '/_control' };
  if (event.data) {
    try {
      const parsed = event.data.json();
      data = Object.assign(data, parsed);
    } catch (_) {
      data.body = event.data.text();
    }
  }
  event.waitUntil(
    self.registration.showNotification(data.title || 'Pi Sandbox', {
      body: data.body || '',
      tag: data.tag || 'pi-sandbox',
      renotify: true,
      data: { url: data.url || '/_control' },
    })
  );
});

self.addEventListener('notificationclick', (event) => {
  event.notification.close();
  const targetURL = new URL((event.notification.data && event.notification.data.url) || '/_control', self.location.origin).href;
  event.waitUntil(
    clients.matchAll({ type: 'window', includeUncontrolled: true }).then((windowClients) => {
      for (const client of windowClients) {
        if (client.url === targetURL && 'focus' in client) {
          return client.focus();
        }
      }
      if (clients.openWindow) {
        return clients.openWindow(targetURL);
      }
    })
  );
});
