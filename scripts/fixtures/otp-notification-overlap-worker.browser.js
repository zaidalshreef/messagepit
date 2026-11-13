/* Run only against disposable workspaces on 8069 (open) or 8070 (local accounts). */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(["http://127.0.0.1:8069", "http://127.0.0.1:8070"].includes(origin), "Use only a disposable notification workspace.");
	const open = origin.endsWith(":8069");
	if (!open) {
		await page.goto(origin + "/auth/login");
		if (new URL(page.url()).pathname.startsWith("/auth/login")) {
			await page.getByLabel("Username").fill("admin");
			await page.getByLabel("Password").fill("synthetic-otp-real-password");
			await page.getByRole("button", { name: "Sign in", exact: true }).click();
			await page.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
		}
	}
	const api = async (method, path, data) => {
		const response = await page.request.fetch(origin + path, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic API returned HTTP ${response.status()}.`);
		const body = await response.text();
		return body ? JSON.parse(body) : null;
	};
	const group = await api("POST", "/api/v1/groups", { name: `OTP worker ${Date.now()}` });
	const project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "Real service worker" });
	const first = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
	const second = await api("POST", `/api/v1/projects/${project.id}/environments`, { name: "Other environment" });
	const statusPath = (id) => `/api/v1/environments/${encodeURIComponent(id)}/otp-notifications`;
	const initial = await api("GET", statusPath(first.id));
	check(initial.configured && initial.public_key, "The disposable API has no synthetic Web Push configuration.");
	const base = `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=`;
	const browser = await page.context().browser().newContext({ storageState: await page.context().storageState() });
	const device = { subscribed: false, release: null, hold: false };
	let cdp;
	try {
		await browser.grantPermissions(["notifications"], { origin });
		await browser.exposeBinding("syntheticOTPDevice", async (_source, action) => {
			if (action === "present") return device.subscribed;
			if (action === "subscribe") { device.subscribed = true; return true; }
			if (action === "unsubscribe") {
				if (device.hold) await new Promise((resolve) => { device.release = resolve; });
				device.subscribed = false;
				return true;
			}
			throw new Error("Unexpected synthetic device action");
		});
		await browser.addInitScript((publicKey) => {
			const raw = atob(publicKey.replace(/-/g, "+").replace(/_/g, "/").padEnd(Math.ceil(publicKey.length / 4) * 4, "="));
			const key = Uint8Array.from(raw, (character) => character.charCodeAt(0));
			const subscription = {
				options: { applicationServerKey: key.buffer },
				unsubscribe: () => window.syntheticOTPDevice("unsubscribe"),
				toJSON: () => ({ endpoint: "https://fcm.googleapis.com/fcm/send/synthetic", keys: { p256dh: publicKey, auth: "AAECAwQFBgcICQoLDA0ODw" } }),
			};
			const manager = {
				getSubscription: async () => await window.syntheticOTPDevice("present") ? subscription : null,
				subscribe: async () => { await window.syntheticOTPDevice("subscribe"); return subscription; },
			};
			Object.defineProperty(ServiceWorkerRegistration.prototype, "pushManager", { configurable: true, get: () => manager });
		}, initial.public_key);
		const monitor = await browser.newPage();
		cdp = await browser.newCDPSession(monitor);
		const registrations = new Map();
		cdp.on("ServiceWorker.workerRegistrationUpdated", ({ registrations: updates }) => {
			for (const registration of updates) if (!registration.isDeleted) registrations.set(registration.scopeURL, registration.registrationId);
		});
		await cdp.send("ServiceWorker.enable");
		const tab = async (environment) => {
			const target = await browser.newPage();
			target.setDefaultTimeout(6000);
			await target.goto(origin + base + encodeURIComponent(environment));
			await target.evaluate(() => navigator.serviceWorker.ready);
			const control = target.locator(".devlab-otp-notifications");
			await control.locator("summary").click();
			return { target, control };
		};
		const a = await tab(first.id);
		await a.control.getByRole("button", { name: "Enable OTP notifications" }).click();
		await a.control.getByText("OTP notifications are enabled for this environment and session.").waitFor();
		const b = await tab(second.id);
		device.hold = true;
		await a.control.getByRole("button", { name: "Disable OTP notifications" }).click();
		for (let attempt = 0; !device.release && attempt < 60; attempt++) await new Promise((resolve) => setTimeout(resolve, 50));
		check(!!device.release, "The delayed device unsubscribe did not begin.");
		await b.control.getByRole("button", { name: "Enable OTP notifications" }).click();
		await b.control.getByText("Notifications are being updated in another tab. Try again.").waitFor();
		device.hold = false;
		device.release();
		device.release = null;
		await a.control.locator("summary").getByText("· Off").waitFor();
		await b.control.getByRole("button", { name: "Enable OTP notifications" }).click();
		await b.control.getByText("OTP notifications are enabled for this environment and session.").waitFor();
		const preference = await b.target.evaluate(() => new Promise((resolve, reject) => {
			const open = indexedDB.open(`mim-devlab-notifications:${location.origin}/`, 1);
			open.onerror = () => reject(open.error);
			open.onsuccess = () => {
				const db = open.result;
				const request = db.transaction("preferences", "readonly").objectStore("preferences").get("otp");
				request.onsuccess = () => { const value = request.result; db.close(); resolve(value); };
				request.onerror = () => { db.close(); reject(request.error); };
			};
		}));
		check(preference?.enabled && preference.environment === second.id && /^[0-9a-f]{32}$/.test(preference.activation), "The real service worker did not retain the selected environment.");
		for (let attempt = 0; !registrations.has(origin + "/") && attempt < 80; attempt++) await new Promise((resolve) => setTimeout(resolve, 50));
		const registrationId = registrations.get(origin + "/");
		check(!!registrationId, "The browser did not expose the synthetic worker registration.");
		const workerNotifications = async () => {
			const worker = browser.serviceWorkers().find((item) => item.url().startsWith(origin + "/service-worker.js"));
			if (!worker) return null;
			try { return await worker.evaluate(async () => (await self.registration.getNotifications({ tag: "mim-devlab-otp" })).map((item) => item.body)); }
			catch { return null; }
		};
		await a.target.close();
		await b.target.close();
		const payload = JSON.stringify({ environment: second.id, activation: preference.activation, code: "246810" });
		await cdp.send("ServiceWorker.deliverPushMessage", { origin, registrationId, data: payload });
		let visible = null;
		for (let attempt = 0; attempt < 80; attempt++) {
			visible = await workerNotifications();
			if (visible?.includes("Code: 246810")) break;
			await new Promise((resolve) => setTimeout(resolve, 50));
		}
		check(visible?.includes("Code: 246810"), "The worker did not show the simulated code while app pages were closed.");
		const checker = await tab(second.id);
		await checker.control.getByRole("button", { name: "Disable OTP notifications" }).click();
		await checker.control.locator("summary").getByText("· Off").waitFor();
		await checker.target.close();
		await cdp.send("ServiceWorker.deliverPushMessage", { origin, registrationId, data: payload });
		await new Promise((resolve) => setTimeout(resolve, 500));
		const remaining = await workerNotifications();
		check(remaining?.length === 0, "The disabled worker showed a stale notification or could not be inspected.");
		check(!(await api("GET", statusPath(second.id))).enabled, "The real server subscription remained enabled after cleanup.");
	} finally {
		if (device.release) device.release();
		if (cdp) await cdp.detach().catch(() => {});
		await browser.close();
	}
	return { result: "PASS", mode: open ? "open" : "local-account", checks: ["real service worker", "real API", "overlapping tabs", "simulated push with pages closed", "stale push after disable"] };
}
