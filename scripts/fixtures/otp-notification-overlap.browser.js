/* Run only against disposable workspaces on 8071 (open) or 8072 (local accounts). */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(["http://127.0.0.1:8071", "http://127.0.0.1:8072"].includes(origin), "Use only a disposable notification workspace.");
	const open = origin.endsWith(":8071");
	if (!open) {
		await page.goto(origin + "/auth/login");
		if (new URL(page.url()).pathname.startsWith("/auth/login")) {
			await page.getByLabel("Username").fill("admin");
			await page.getByLabel("Password").fill("synthetic-otp-overlap-password");
			await page.getByRole("button", { name: "Sign in", exact: true }).click();
			await page.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
		}
	}
	const api = async (method, path, data) => {
		const response = await page.request.fetch(origin + path, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic setup returned HTTP ${response.status()}.`);
		const body = await response.text();
		return body ? JSON.parse(body) : null;
	};
	const group = await api("POST", "/api/v1/groups", { name: `OTP overlap ${Date.now()}` });
	const project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "Shared notification device" });
	const first = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
	const second = await api("POST", `/api/v1/projects/${project.id}/environments`, { name: "Second environment" });
	const base = `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=`;
	const storageState = await page.context().storageState();
	const failures = [];
	const passed = [];

	async function run(name, options, verify) {
		const browser = await page.context().browser().newContext({ storageState });
		const state = { active: first.id, subscribed: true, preference: first.id, hold: !!options.hold, release: null, holdPreference: !!options.holdPreference, releasePreference: null, failGet: 0, dropPost: !!options.dropPost, failDelete: !!options.failDelete, events: [], posts: [], deletes: [] };
		try {
			await browser.exposeBinding("syntheticOTPDevice", async (_source, action, value) => {
				state.events.push(action);
				if (action === "present") return state.subscribed;
				if (action === "subscribe") { state.subscribed = true; return true; }
				if (action === "unsubscribe") {
					if (state.hold) await new Promise((resolve) => { state.release = resolve; });
					state.subscribed = false;
					return true;
				}
				if (action === "preference") {
					if (value.enabled && state.holdPreference) await new Promise((resolve) => { state.releasePreference = resolve; });
					state.preference = value.enabled ? value.environment : "";
					return true;
				}
				if (action === "close") return true;
				throw new Error("Unexpected synthetic device action");
			});
			await browser.addInitScript(({ noBroadcast, noLocks }) => {
				if (noBroadcast) delete window.BroadcastChannel;
				if (noLocks) Object.defineProperty(navigator, "locks", { configurable: true, value: undefined });
				window.addEventListener("focus", (event) => event.stopImmediatePropagation(), true);
				document.addEventListener("visibilitychange", (event) => event.stopImmediatePropagation(), true);
				const subscription = {
					options: { applicationServerKey: new Uint8Array([1, 2, 3]).buffer },
					unsubscribe: () => window.syntheticOTPDevice("unsubscribe"),
					toJSON: () => ({ endpoint: "https://fcm.googleapis.com/fcm/send/synthetic", keys: { p256dh: "synthetic", auth: "synthetic" } }),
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
			}, { noBroadcast: !!options.noBroadcast, noLocks: !!options.noLocks });
			await browser.route("**/otp-notifications", async (route) => {
				const request = route.request();
				const environment = decodeURIComponent(new URL(request.url()).pathname.split("/").at(-2));
				if (request.method() === "GET") {
					if (state.failGet-- > 0) return route.fulfill({ status: 503, body: "synthetic status failure" });
					return route.fulfill({ status: 200, json: { configured: true, enabled: state.active === environment, public_key: "AQID" } });
				}
				if (request.method() === "POST") { state.posts.push(environment); state.active = environment; if (state.dropPost) return route.abort(); return route.fulfill({ status: 204 }); }
				if (request.method() === "DELETE") { state.deletes.push(environment); if (state.failDelete) return route.fulfill({ status: 503, body: "synthetic delete failure" }); if (state.active === environment) state.active = ""; return route.fulfill({ status: 204 }); }
				return route.abort();
			});
			const tab = async (environment) => {
				const target = await browser.newPage();
				target.setDefaultTimeout(4000);
				await target.goto(origin + base + encodeURIComponent(environment));
				const control = target.locator(".devlab-otp-notifications");
				await control.locator("summary").click();
				return { target, control };
			};
			await verify({ tab, state });
			passed.push(name);
		} catch (error) {
			failures.push(`${name}: ${error.message.split("\n")[0]}`);
		} finally {
			if (state.release) state.release();
			if (state.releasePreference) state.releasePreference();
			await browser.close();
		}
	}

	await run("overlapping disable and enable", { hold: true }, async ({ tab, state }) => {
		const a = await tab(first.id);
		const b = await tab(second.id);
		await a.control.getByRole("button", { name: "Disable OTP notifications" }).click();
		for (let attempt = 0; !state.release && attempt < 40; attempt++) await new Promise((resolve) => setTimeout(resolve, 50));
		check(!!state.release, "The first device cleanup did not start.");
		await b.control.getByRole("button", { name: "Enable OTP notifications" }).click();
		await b.target.waitForFunction(() => {
			const text = document.querySelector(".devlab-otp-notifications")?.textContent || "";
			return text.includes("OTP notifications are enabled for this environment and session.") || text.includes("Notifications are being updated in another tab. Try again.");
		});
		const busy = await b.control.getByText("Notifications are being updated in another tab. Try again.").count();
		if (busy) check(!state.posts.includes(second.id), "The second tab changed the server while device cleanup was pending.");
		state.hold = false;
		state.release();
		state.release = null;
		await a.control.locator("summary").getByText("· Off").waitFor();
		if (busy) {
			await b.control.getByRole("button", { name: "Enable OTP notifications" }).click();
			await b.control.getByText("OTP notifications are enabled for this environment and session.").waitFor();
		}
		check(state.active === second.id && state.preference === second.id && state.subscribed, "A delayed disable removed the newer environment's device subscription.");
	});

	await run("stale tab does not disable a newer environment", { noBroadcast: true }, async ({ tab, state }) => {
		const a = await tab(first.id);
		await a.control.locator("summary").getByText("· On").waitFor();
		state.active = second.id;
		state.preference = second.id;
		state.events = [];
		await a.control.getByRole("button", { name: "Disable OTP notifications" }).click();
		await a.control.locator("summary").getByText("· Off").waitFor();
		check(state.active === second.id && state.preference === second.id && state.subscribed && !state.deletes.length, "A stale tab removed another environment's subscription.");
	});

	await run("overlapping enables", { holdPreference: true }, async ({ tab, state }) => {
		state.active = "";
		state.preference = "";
		const a = await tab(first.id);
		const b = await tab(second.id);
		await a.control.getByRole("button", { name: "Enable OTP notifications" }).click();
		for (let attempt = 0; !state.releasePreference && attempt < 40; attempt++) await new Promise((resolve) => setTimeout(resolve, 50));
		check(!!state.releasePreference, "The first enable did not reach device setup.");
		await b.control.getByRole("button", { name: "Enable OTP notifications" }).click();
		await b.control.getByText("Notifications are being updated in another tab. Try again.").waitFor();
		check(!state.posts.length, "A second enable reached the server while the first was pending.");
		state.holdPreference = false;
		state.releasePreference();
		state.releasePreference = null;
		await a.control.getByText("OTP notifications are enabled for this environment and session.").waitFor();
		await b.control.getByRole("button", { name: "Enable OTP notifications" }).click();
		await b.control.getByText("OTP notifications are enabled for this environment and session.").waitFor();
		check(state.active === second.id && state.preference === second.id && state.subscribed, "The final enable did not retain its device subscription.");
	});

	await run("disable while another tab enables", { holdPreference: true }, async ({ tab, state }) => {
		const a = await tab(first.id);
		const b = await tab(second.id);
		await b.control.getByRole("button", { name: "Enable OTP notifications" }).click();
		for (let attempt = 0; !state.releasePreference && attempt < 40; attempt++) await new Promise((resolve) => setTimeout(resolve, 50));
		check(!!state.releasePreference, "The enable did not reach device setup.");
		await a.control.getByRole("button", { name: "Disable OTP notifications" }).click();
		await a.control.getByText("Notifications are being updated in another tab. Try again.").waitFor();
		check(!state.deletes.length && state.subscribed, "A disable interrupted the pending enable.");
		state.holdPreference = false;
		state.releasePreference();
		state.releasePreference = null;
		await b.control.getByText("OTP notifications are enabled for this environment and session.").waitFor();
		check(state.active === second.id && state.preference === second.id && state.subscribed, "The pending enable did not finish safely.");
	});

	await run("environment changes during enable", { holdPreference: true }, async ({ tab, state }) => {
		state.active = "";
		state.preference = "";
		const a = await tab(first.id);
		await a.control.getByRole("button", { name: "Enable OTP notifications" }).click();
		for (let attempt = 0; !state.releasePreference && attempt < 40; attempt++) await new Promise((resolve) => setTimeout(resolve, 50));
		check(!!state.releasePreference, "The enable did not reach device setup.");
		await a.target.getByRole("button", { name: "Change", exact: true }).click();
		await a.target.getByLabel("Environment", { exact: true }).selectOption(second.id);
		state.holdPreference = false;
		state.releasePreference();
		state.releasePreference = null;
		for (let attempt = 0; state.events.filter((event) => event === "preference").length < 2 && attempt < 40; attempt++) await new Promise((resolve) => setTimeout(resolve, 50));
		await a.control.locator("summary").getByText("· Off").waitFor();
		check(state.events.filter((event) => event === "preference").length >= 2 && !state.posts.length && !state.active && !state.preference, "A changed environment was enabled by an old request.");
	});

	await run("failed status recheck", {}, async ({ tab, state }) => {
		const a = await tab(first.id);
		await a.control.locator("summary").getByText("· On").waitFor();
		state.failGet = 1;
		state.events = [];
		await a.control.getByRole("button", { name: "Disable OTP notifications" }).click();
		await a.control.getByText("Unable to check current notification settings. Check your connection and try again.").waitFor();
		check(state.active === first.id && state.subscribed && !state.deletes.length && !state.events.includes("unsubscribe"), "A failed status check changed the subscription.");
		await a.control.getByRole("button", { name: "Disable OTP notifications" }).click();
		await a.control.locator("summary").getByText("· Off").waitFor();
		check(!state.active && !state.subscribed, "Retry did not turn off the subscription.");
	});

	await run("lost enable response and failed rollback", { dropPost: true, failDelete: true }, async ({ tab, state }) => {
		state.active = "";
		state.preference = "";
		const a = await tab(first.id);
		await a.control.getByRole("button", { name: "Enable OTP notifications" }).click();
		await a.control.getByText("Could not confirm whether alerts were enabled. Check your connection and try again.").waitFor();
		check(await a.control.locator("summary").getByText("· Status unavailable").isVisible(), "An unknown server state was reported as off.");
		check(state.active === first.id && state.deletes.includes(first.id), "The failed enable was not followed by a rollback attempt.");
		state.failDelete = false;
		await a.control.getByRole("button", { name: "Try again" }).click();
		await a.control.getByText("Device notification settings may be out of sync. Disable alerts here, then enable them again.").waitFor();
		await a.control.getByRole("button", { name: "Disable OTP notifications" }).click();
		await a.control.locator("summary").getByText("· Off").waitFor();
		check(!state.active, "The subscription remained active after recovery.");
	});

	await run("lost enable response with successful rollback", { dropPost: true }, async ({ tab, state }) => {
		state.active = "";
		state.preference = "";
		const a = await tab(first.id);
		await a.control.getByRole("button", { name: "Enable OTP notifications" }).click();
		await a.control.getByText("Could not confirm whether alerts were enabled. Check your connection and try again.").waitFor();
		check(await a.control.locator("summary").getByText("· Status unavailable").isVisible(), "The outcome of the failed enable was not marked unknown.");
		check(!state.active && !state.preference && state.deletes.includes(first.id), "The failed enable was not rolled back.");
		state.dropPost = false;
		await a.control.getByRole("button", { name: "Try again" }).click();
		await a.control.locator("summary").getByText("· Off").waitFor();
		await a.control.getByRole("button", { name: "Enable OTP notifications" }).click();
		await a.control.getByText("OTP notifications are enabled for this environment and session.").waitFor();
		check(state.active === first.id && state.preference === first.id, "The retry did not enable notifications.");
	});

	await run("browser without Web Locks", { noLocks: true }, async ({ tab, state }) => {
		const a = await tab(first.id);
		await a.control.getByText("This browser cannot coordinate notification changes between tabs. Use one tab at a time.").waitFor();
		await a.control.getByRole("button", { name: "Disable OTP notifications" }).click();
		await a.control.locator("summary").getByText("· Off").waitFor();
		check(!state.active && !state.subscribed, "The fallback prevented a normal disable.");
	});
	if (failures.length) throw new Error(JSON.stringify({ failures, passed }));
	return { result: "PASS", mode: open ? "open" : "local-account", checks: passed };
}
