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
	const group = await api("POST", "/api/v1/groups", { name: `Real OTP overlap ${Date.now()}` });
	const project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "Shared device" });
	const first = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
	const second = await api("POST", `/api/v1/projects/${project.id}/environments`, { name: "Other environment" });
	const statusPath = (id) => `/api/v1/environments/${encodeURIComponent(id)}/otp-notifications`;
	const initial = await api("GET", statusPath(first.id));
	check(initial.configured && initial.public_key, "The disposable API has no synthetic Web Push configuration.");
	await api("POST", statusPath(first.id), {
		subscription: { endpoint: "https://fcm.googleapis.com/fcm/send/synthetic", keys: { p256dh: initial.public_key, auth: "AAECAwQFBgcICQoLDA0ODw" } },
		activation: "0123456789abcdef0123456789abcdef",
	});
	const base = `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=`;
	const browser = await page.context().browser().newContext({ storageState: await page.context().storageState() });
	const device = { subscribed: true, preference: first.id, release: null, hold: true };
	try {
		await browser.exposeBinding("syntheticOTPDevice", async (_source, action, value) => {
			if (action === "present") return device.subscribed;
			if (action === "subscribe") { device.subscribed = true; return true; }
			if (action === "unsubscribe") {
				if (device.hold) await new Promise((resolve) => { device.release = resolve; });
				device.subscribed = false;
				return true;
			}
			if (action === "preference") { device.preference = value.enabled ? value.environment : ""; return true; }
			if (action === "close") return true;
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
			const worker = {
				active: { postMessage: (data, ports) => { window.syntheticOTPDevice("preference", data).then(() => ports[0].postMessage({ ok: true })); } },
				pushManager: {
					getSubscription: async () => await window.syntheticOTPDevice("present") ? subscription : null,
					subscribe: async () => { await window.syntheticOTPDevice("subscribe"); return subscription; },
				},
				getNotifications: async () => [{ close: () => window.syntheticOTPDevice("close") }],
			};
			Object.defineProperty(navigator, "serviceWorker", { configurable: true, value: { ready: Promise.resolve(worker), register: async () => worker } });
			Object.defineProperty(window, "PushManager", { configurable: true, value: function PushManager() {} });
			const Notification = function Notification() {};
			Notification.permission = "granted";
			Notification.requestPermission = async () => "granted";
			Object.defineProperty(window, "Notification", { configurable: true, value: Notification });
		}, initial.public_key);
		const tab = async (environment) => {
			const target = await browser.newPage();
			target.setDefaultTimeout(5000);
			await target.goto(origin + base + encodeURIComponent(environment));
			const control = target.locator(".devlab-otp-notifications");
			await control.locator("summary").click();
			return control;
		};
		const a = await tab(first.id);
		const b = await tab(second.id);
		await a.getByRole("button", { name: "Disable OTP notifications" }).click();
		for (let attempt = 0; !device.release && attempt < 40; attempt++) await new Promise((resolve) => setTimeout(resolve, 50));
		check(!!device.release, "Device cleanup did not begin.");
		await b.getByRole("button", { name: "Enable OTP notifications" }).click();
		await b.getByText("Notifications are being updated in another tab. Try again.").waitFor();
		check(!(await api("GET", statusPath(second.id))).enabled, "The other environment was enabled while device cleanup was pending.");
		device.hold = false;
		device.release();
		device.release = null;
		await a.locator("summary").getByText("· Off").waitFor();
		await b.getByRole("button", { name: "Enable OTP notifications" }).click();
		await b.getByText("OTP notifications are enabled for this environment and session.").waitFor();
		check((await api("GET", statusPath(second.id))).enabled && !(await api("GET", statusPath(first.id))).enabled, "The real API selected the wrong environment.");
		check(device.subscribed && device.preference === second.id, "The new environment did not retain the simulated device subscription.");
		await b.getByRole("button", { name: "Disable OTP notifications" }).click();
		await b.locator("summary").getByText("· Off").waitFor();
		check(!(await api("GET", statusPath(second.id))).enabled, "Cleanup did not disable the real API subscription.");
		let dropEnableResponse = true;
		let failRollback = true;
		await browser.route("**/otp-notifications", async (route) => {
			if (route.request().method() === "POST" && dropEnableResponse) {
				dropEnableResponse = false;
				const response = await route.fetch();
				check(response.status() === 204, "The real API did not accept the injected enable.");
				return route.abort();
			}
			if (route.request().method() === "DELETE" && failRollback) {
				failRollback = false;
				return route.fulfill({ status: 503, body: "synthetic rollback failure" });
			}
			return route.continue();
		});
		await b.getByRole("button", { name: "Enable OTP notifications" }).click();
		await b.getByText("Could not confirm whether alerts were enabled. Check your connection and try again.").waitFor();
		check((await api("GET", statusPath(second.id))).enabled, "The injected real enable was not retained after rollback failure.");
		await b.getByRole("button", { name: "Try again" }).click();
		await b.getByText("Device notification settings may be out of sync. Disable alerts here, then enable them again.").waitFor();
		await b.getByRole("button", { name: "Disable OTP notifications" }).click();
		await b.locator("summary").getByText("· Off").waitFor();
		check(!(await api("GET", statusPath(second.id))).enabled, "Recovery did not disable the real API subscription.");
	} finally {
		if (device.release) device.release();
		await browser.close();
	}
	return { result: "PASS", mode: open ? "open" : "local-account", checks: ["real API overlap", "browser lock and retry", "selected environment retained", "lost response and rollback failure", "cleanup"] };
}
