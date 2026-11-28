// Network-only: never persist authenticated pages, API responses, or captured data.
self.addEventListener("install", () => self.skipWaiting());
self.addEventListener("activate", (event) => event.waitUntil(self.clients.claim()));

function notificationPreference(value) {
	return new Promise((resolve, reject) => {
		const open = indexedDB.open(`mim-devlab-notifications:${self.registration.scope}`, 1);
		open.onupgradeneeded = () => open.result.createObjectStore("preferences");
		open.onerror = () => reject(open.error);
		open.onsuccess = () => {
			const db = open.result;
			const transaction = db.transaction("preferences", value === undefined ? "readonly" : "readwrite");
			const store = transaction.objectStore("preferences");
			const request = value === undefined ? store.get("otp") : store.put(value, "otp");
			let result = null;
			request.onsuccess = () => {
				result = request.result;
			};
			transaction.oncomplete = () => {
				db.close();
				resolve(result);
			};
			transaction.onerror = () => {
				db.close();
				reject(transaction.error);
			};
		};
	});
}

self.addEventListener("message", (event) => {
	if (
		event.data?.type !== "otp-notifications" ||
		typeof event.data.enabled !== "boolean" ||
		(event.data.enabled && (typeof event.data.environment !== "string" || !event.data.environment)) ||
		(event.data.enabled &&
			(typeof event.data.activation !== "string" || !/^[0-9a-f]{32}$/.test(event.data.activation))) ||
		!event.ports[0]
	)
		return;
	event.waitUntil(
		notificationPreference({
			enabled: event.data.enabled,
			environment: event.data.enabled ? event.data.environment : "",
			activation: event.data.enabled ? event.data.activation : "",
		})
			.then(() => event.ports[0].postMessage({ ok: true }))
			.catch(() => event.ports[0].postMessage({ ok: false })),
	);
});

self.addEventListener("push", (event) => {
	event.waitUntil(
		(async () => {
			const preference = await notificationPreference().catch(() => null);
			if (!preference?.enabled) return;
			let payload;
			try {
				payload = event.data?.json();
			} catch {
				return;
			}
			if (
				payload?.environment !== preference.environment ||
				payload?.activation !== preference.activation ||
				typeof payload?.code !== "string" ||
				!/^[0-9]{4,10}$/.test(payload.code)
			)
				return;
			await self.registration.showNotification("MIM DevLab verification code", {
				body: `Code: ${payload.code}`,
				icon: new URL("pwa-icon-192.png?dev", self.registration.scope).href,
				tag: "mim-devlab-otp",
			});
		})(),
	);
});

self.addEventListener("notificationclick", (event) => {
	event.notification.close();
	event.waitUntil(
		(async () => {
			const clients = await self.clients.matchAll({ type: "window", includeUncontrolled: true });
			const existing = clients.find((client) => client.url.startsWith(self.registration.scope));
			if (existing) return existing.focus();
			return self.clients.openWindow(new URL("projects", self.registration.scope).href);
		})(),
	);
});

/** Build the network-first offline fallback. Prefer Arabic when Accept-Language starts with ar. */
function offlineFallbackHTML(request) {
	const accept = String(request.headers.get("Accept-Language") || "")
		.toLowerCase()
		.split(",")[0]
		.trim();
	const arabic = accept.startsWith("ar");
	const lang = arabic ? "ar" : "en";
	const dir = arabic ? "rtl" : "ltr";
	const title = arabic ? "غير متصل · MIM DevLab" : "Offline · MIM DevLab";
	const heading = arabic ? "أنت غير متصل" : "You are offline";
	const body = arabic
		? "أعد الاتصال لفتح MIM DevLab. لا تُخزَّن البيانات الملتقطة للاستخدام دون اتصال."
		: "Reconnect to open MIM DevLab. Captured data is not stored for offline access.";
	return `<!doctype html><html lang="${lang}" dir="${dir}"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="theme-color" content="#f9fafb" media="(prefers-color-scheme: light)"><meta name="theme-color" content="#111827" media="(prefers-color-scheme: dark)"><title>${title}</title><style>body{font:16px system-ui,sans-serif;background:#f9fafb;color:#111827;margin:0;padding:3rem 1.25rem}main{max-width:36rem;margin:auto}h1{color:#0f766e}p{line-height:1.5}@media(prefers-color-scheme:dark){body{background:#111827;color:#f3f4f6}h1{color:#1ad9c7}}</style><main><h1>${heading}</h1><p>${body}</p></main></html>`;
}

self.addEventListener("fetch", (event) => {
	const request = event.request;
	if (request.method !== "GET" || request.mode !== "navigate" || !request.url.startsWith(self.registration.scope))
		return;
	event.respondWith(
		fetch(request).catch(
			() =>
				new Response(offlineFallbackHTML(request), {
					status: 503,
					headers: {
						"Content-Type": "text/html; charset=utf-8",
						"Cache-Control": "no-store",
						"Content-Security-Policy": "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'",
					},
				}),
		),
	);
});
