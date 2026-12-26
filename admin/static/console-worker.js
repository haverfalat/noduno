// Only console navigations get an offline page. API and device traffic stay network-only.
self.addEventListener('fetch', (event) => {
	const url = new URL(event.request.url);
	if (event.request.mode !== 'navigate' || url.origin !== self.location.origin ||
		!url.href.startsWith(self.registration.scope)) return;
	event.respondWith(fetch(event.request).catch(() => new Response(
		'<!doctype html><html lang="en"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Noduno offline</title><body style="font:1rem system-ui;background:#161d29;color:white;padding:2rem"><h1>Noduno is offline</h1><p>Reconnect to your server to use device controls.</p><a style="color:#9bc5ff" href="">Try again</a></body></html>',
		{ headers: { 'Content-Type': 'text/html; charset=utf-8' } }
	)));
});
