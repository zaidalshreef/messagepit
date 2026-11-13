/* Run only against disposable workspaces on 8069 (open) or 8070 (local accounts). */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(["http://127.0.0.1:8069", "http://127.0.0.1:8070"].includes(origin), "Use only a disposable notification workspace.");
	const open = origin.endsWith(":8069");
	page.setDefaultTimeout(5000);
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
		check(response.ok(), `Synthetic API setup returned HTTP ${response.status()}.`);
		const body = await response.text();
		return body ? JSON.parse(body) : null;
	};
	const group = await api("POST", "/api/v1/groups", { name: `OTP API ${Date.now()}` });
	const project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "Synthetic notification API" });
	const first = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
	const second = await api("POST", `/api/v1/projects/${project.id}/environments`, { name: "Second environment" });
	const base = `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=`;
	const status = async (id) => (await api("GET", `/api/v1/environments/${encodeURIComponent(id)}/otp-notifications`)).enabled;
	await page.addInitScript(() => {
		// Verify cross-tab updates independently from focus/visibility refreshes.
		window.addEventListener("focus", (event) => event.stopImmediatePropagation(), true);
		document.addEventListener("visibilitychange", (event) => event.stopImmediatePropagation(), true);
		window.syntheticOTPEvents = [];
		let subscription = null;
		const encode = (bytes) => btoa(String.fromCharCode(...bytes)).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
		const worker = {
			active: { postMessage: (data, ports) => { window.syntheticOTPEvents.push(data.enabled ? "preference-on" : "preference-off"); ports[0].postMessage({ ok: true }); } },
			pushManager: {
				getSubscription: async () => subscription,
				subscribe: async ({ applicationServerKey }) => {
					const bytes = new Uint8Array(applicationServerKey);
					subscription = {
						options: { applicationServerKey: bytes.buffer },
						toJSON: () => ({ endpoint: "https://fcm.googleapis.com/fcm/send/synthetic", keys: { p256dh: encode(bytes), auth: "AAECAwQFBgcICQoLDA0ODw" } }),
						unsubscribe: async () => { window.syntheticOTPEvents.push("unsubscribe"); subscription = null; return true; },
					};
					return subscription;
				},
			},
			getNotifications: async () => [{ close: () => window.syntheticOTPEvents.push("close-notification") }],
		};
		Object.defineProperty(navigator, "serviceWorker", { configurable: true, value: { ready: Promise.resolve(worker), register: async () => worker } });
		Object.defineProperty(window, "PushManager", { configurable: true, value: function PushManager() {} });
		const Notification = function Notification() {};
		Notification.permission = "granted";
		Notification.requestPermission = async () => "granted";
		Object.defineProperty(window, "Notification", { configurable: true, value: Notification });
	});
	await page.goto(origin + base + encodeURIComponent(first.id));
	const control = page.locator(".devlab-otp-notifications");
	await control.locator("summary").click();
	await control.getByRole("button", { name: "Enable OTP notifications" }).click();
	await control.getByText("OTP notifications are enabled for this environment and session.").waitFor();
	check(await status(first.id), "The real API did not record the first subscription.");
	await page.getByRole("button", { name: "Change", exact: true }).click();
	await page.getByLabel("Environment", { exact: true }).selectOption(second.id);
	await control.locator("summary").getByText("· Off").waitFor();
	await control.getByRole("button", { name: "Enable OTP notifications" }).click();
	await control.getByText("OTP notifications are enabled for this environment and session.").waitFor();
	check(!(await status(first.id)) && await status(second.id), "The real API did not replace the selected environment.");
	await control.getByRole("button", { name: "Disable OTP notifications" }).click();
	await control.getByText("OTP notifications are off on this device.").waitFor();
	check(!(await status(second.id)), "The real API still reported an enabled subscription after disable.");
	const events = await page.evaluate(() => window.syntheticOTPEvents);
	check(events.includes("preference-on") && events.includes("preference-off") && events.includes("unsubscribe"), "The fake device cleanup did not run.");
	await control.getByRole("button", { name: "Enable OTP notifications" }).click();
	await control.getByText("OTP notifications are enabled for this environment and session.").waitFor();
	const unsupported = await page.context().newPage();
	try {
		await unsupported.addInitScript(() => { Object.defineProperty(window, "isSecureContext", { configurable: true, value: false }); });
		await unsupported.goto(origin + base + encodeURIComponent(second.id));
		const other = unsupported.locator(".devlab-otp-notifications");
		await other.locator("summary").click();
		await other.getByRole("button", { name: "Disable OTP notifications" }).click();
		await other.getByText("Server alerts are off. Check device settings for any remaining alerts.").waitFor();
		check(!(await status(second.id)), "The real API was not disabled without browser push support.");
		await control.locator("summary").getByText("· Off").waitFor();
	} finally {
		await unsupported.close();
	}
	return { result: "PASS", mode: open ? "open" : "local-account", checks: ["real API enable", "environment replacement", "real API disable", "disable without browser support", "cross-tab status", "synthetic device cleanup"] };
}
