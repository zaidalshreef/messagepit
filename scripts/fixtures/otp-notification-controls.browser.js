/* Run only against disposable workspaces on 8067 (open) or 8068 (local accounts). */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(["http://127.0.0.1:8067", "http://127.0.0.1:8068"].includes(origin), "Use only a disposable notification workspace.");
	const open = origin.endsWith(":8067");
	if (!open) {
		await page.goto(origin + "/auth/login");
		if (new URL(page.url()).pathname.startsWith("/auth/login")) {
			await page.getByLabel("Username").fill("admin");
			await page.getByLabel("Password").fill("synthetic-otp-controls-password");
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
	const group = await api("POST", "/api/v1/groups", { name: `OTP controls ${Date.now()}` });
	const project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "Synthetic notifications" });
	const first = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
	const second = await api("POST", `/api/v1/projects/${project.id}/environments`, { name: "Other environment" });
	const path = `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(first.id)}`;
	const storageState = await page.context().storageState();
	const failures = [];
	const passed = [];

	async function run(name, options, verify) {
		const context = await page.context().browser().newContext({ storageState, viewport: { width: 390, height: 844 } });
		const state = { enabled: { [first.id]: options.enabled !== false, [second.id]: false }, deletes: [], gets: [], failGet: options.failGet || 0, failDelete: options.failDelete || 0, releaseDelete: null, finishedDelete: false };
		try {
			await context.addInitScript(({ supported, failUnsubscribe, permission, noBroadcast }) => {
				window.syntheticOTPEvents = [];
				if (noBroadcast) delete window.BroadcastChannel;
				if (!supported) {
					Object.defineProperty(window, "isSecureContext", { configurable: true, value: false });
					return;
				}
				let present = true;
				const subscription = {
					options: { applicationServerKey: new Uint8Array([1, 2, 3]).buffer },
					unsubscribe: async () => {
						window.syntheticOTPEvents.push("unsubscribe");
						if (failUnsubscribe) throw new Error("synthetic device cleanup failure");
						present = false;
						return true;
					},
					toJSON: () => ({ endpoint: "https://fcm.googleapis.com/fcm/send/synthetic", keys: { p256dh: "synthetic", auth: "synthetic" } }),
				};
				const worker = {
					active: { postMessage: (data, ports) => { window.syntheticOTPEvents.push(data.enabled ? "preference-on" : "preference-off"); ports[0].postMessage({ ok: true }); } },
					pushManager: { getSubscription: async () => present ? subscription : null, subscribe: async () => { present = true; return subscription; } },
					getNotifications: async () => [{ close: () => window.syntheticOTPEvents.push("close-notification") }],
				};
				Object.defineProperty(navigator, "serviceWorker", { configurable: true, value: { ready: Promise.resolve(worker), register: async () => worker } });
				Object.defineProperty(window, "PushManager", { configurable: true, value: function PushManager() {} });
				const Notification = function Notification() {};
				Notification.permission = permission;
				Notification.requestPermission = async () => { window.dispatchEvent(new Event("focus")); return permission; };
				Object.defineProperty(window, "Notification", { configurable: true, value: Notification });
			}, { supported: options.supported !== false, failUnsubscribe: !!options.failUnsubscribe, permission: options.permission || "granted", noBroadcast: !!options.noBroadcast });
			await context.route("**/otp-notifications", async (route) => {
				const request = route.request();
				const environment = decodeURIComponent(new URL(request.url()).pathname.split("/").at(-2));
				if (request.method() === "GET") {
					state.gets.push(environment);
					if (state.failGet-- > 0) return route.fulfill({ status: 503, body: "synthetic error" });
					return route.fulfill({ status: 200, json: { configured: true, enabled: !!state.enabled[environment], public_key: "AQID" } });
				}
				if (request.method() === "DELETE") {
					state.deletes.push(environment);
					if (options.delayDelete) await new Promise((resolve) => { state.releaseDelete = resolve; });
					state.finishedDelete = true;
					if (state.failDelete-- > 0) return route.fulfill({ status: 503, body: "synthetic error" });
					state.enabled[environment] = false;
					return route.fulfill({ status: 204 });
				}
				if (request.method() === "POST") {
					state.enabled = { [first.id]: false, [second.id]: false, [environment]: true };
					return route.fulfill({ status: 204 });
				}
				return route.abort();
			});
			const target = await context.newPage();
			target.setDefaultTimeout(4000);
			await target.goto(origin + path);
			const control = target.locator(".devlab-otp-notifications");
			await control.locator("summary").click();
			await verify({ target, control, state });
			passed.push(name);
		} catch (error) {
			failures.push(`${name}: ${error.message.split("\n")[0]}`);
		} finally {
			if (state.releaseDelete) state.releaseDelete();
			await context.close();
		}
	}

	await run("disable without browser push support", { supported: false }, async ({ control, state }) => {
		await control.locator("summary").getByText("· On").waitFor();
		check(await control.getByRole("button", { name: "Disable OTP notifications" }).count() === 1, "No disable control is available.");
		await control.getByRole("button", { name: "Disable OTP notifications" }).click();
		await control.getByText("Server alerts are off. Check device settings for any remaining alerts.").waitFor();
		check(state.deletes.includes(first.id) && !state.enabled[first.id], "The server subscription was not disabled.");
	});
	await run("enable and disable", { enabled: false }, async ({ target, control, state }) => {
		await control.getByRole("button", { name: "Enable OTP notifications" }).click();
		await control.getByText("OTP notifications are enabled for this environment and session.").waitFor();
		check(state.enabled[first.id] && await control.locator("summary").getByText("· On").isVisible(), "Enable did not update the selected environment.");
		await control.getByRole("button", { name: "Disable OTP notifications" }).click();
		await control.getByText("OTP notifications are off on this device.").waitFor();
		const events = await target.evaluate(() => window.syntheticOTPEvents);
		check(!state.enabled[first.id] && events.includes("preference-on") && events.includes("preference-off") && events.includes("unsubscribe"), "The enable/disable lifecycle did not clean up the device.");
	});
	await run("device cleanup failure", { failUnsubscribe: true }, async ({ target, control, state }) => {
		await control.getByRole("button", { name: "Disable OTP notifications" }).click();
		for (let attempt = 0; !state.deletes.length && attempt < 30; attempt++) await new Promise((resolve) => setTimeout(resolve, 50));
		check(state.deletes.includes(first.id), "Device failure prevented server disable.");
		await control.getByText("Server alerts are off. Check device settings for any remaining alerts.").waitFor();
		check(state.deletes.includes(first.id) && !state.enabled[first.id], "Device failure prevented server disable.");
		const events = await target.evaluate(() => window.syntheticOTPEvents);
		check(events.includes("preference-off") && events.includes("unsubscribe") && events.includes("close-notification"), "Device cleanup did not attempt all available steps.");
	});
	await run("server disable failure and retry", { failDelete: 1 }, async ({ control, state }) => {
		await control.getByRole("button", { name: "Disable OTP notifications" }).click();
		for (let attempt = 0; !state.finishedDelete && attempt < 40; attempt++) await new Promise((resolve) => setTimeout(resolve, 50));
		check(state.finishedDelete, "The server disable request did not finish.");
		check(state.enabled[first.id] && await control.locator("summary").getByText("· On").isVisible(), "The UI reported off while the server remained on.");
		await control.getByText("Could not turn off server alerts. Check your connection and try again.").waitFor();
		await control.getByRole("button", { name: "Disable OTP notifications" }).click();
		await control.locator("summary").getByText("· Off").waitFor();
		check(state.deletes.length === 2 && !state.enabled[first.id], "The disable retry did not reach the server.");
	});
	await run("unavailable status and retry", { failGet: 1, supported: false }, async ({ control }) => {
		await control.getByText("Unable to load notification settings. Refresh and try again.").waitFor();
		check(await control.locator("summary").getByText("· Status unavailable").isVisible(), "A failed status request was shown as off.");
		await control.getByRole("button", { name: "Try again" }).click();
		await control.locator("summary").getByText("· On").waitFor();
	});
	await run("refresh on focus without cross-tab messaging", { noBroadcast: true }, async ({ target, control, state }) => {
		await control.locator("summary").getByText("· On").waitFor();
		state.enabled[first.id] = false;
		await target.evaluate(() => window.dispatchEvent(new Event("focus")));
		await control.locator("summary").getByText("· Off").waitFor();
	});
	await run("switch environments during disable", { delayDelete: true }, async ({ target, control, state }) => {
		await control.getByRole("button", { name: "Disable OTP notifications" }).click();
		await target.waitForFunction(() => window.syntheticOTPEvents.includes("preference-off"));
		for (let attempt = 0; !state.releaseDelete && attempt < 40; attempt++) await new Promise((resolve) => setTimeout(resolve, 50));
		check(!!state.releaseDelete, "The pending server disable did not start.");
		await target.getByRole("button", { name: "Change", exact: true }).click();
		await target.getByLabel("Environment", { exact: true }).selectOption(second.id);
		await control.locator("summary").getByText("· Off").waitFor();
		state.releaseDelete();
		state.releaseDelete = null;
		for (let attempt = 0; !state.finishedDelete && attempt < 40; attempt++) await new Promise((resolve) => setTimeout(resolve, 50));
		await target.waitForTimeout(200);
		check(!(await control.getByText("OTP notifications are off on this device.").count()), "The old environment's result appeared in the new environment.");
		check(state.deletes.length === 1 && state.deletes[0] === first.id, "The wrong environment was disabled.");
	});
	await run("peer update during disable", { delayDelete: true }, async ({ target, control, state }) => {
		await control.getByRole("button", { name: "Disable OTP notifications" }).click();
		for (let attempt = 0; !state.releaseDelete && attempt < 40; attempt++) await new Promise((resolve) => setTimeout(resolve, 50));
		check(!!state.releaseDelete, "The pending server disable did not start.");
		const initialGets = state.gets.length;
		await target.evaluate(() => { const channel = new BroadcastChannel("mim-devlab-otp:/"); channel.postMessage("changed"); channel.close(); });
		await target.waitForTimeout(100);
		check(state.gets.length === initialGets, "A peer update interrupted the pending operation.");
		state.releaseDelete();
		state.releaseDelete = null;
		for (let attempt = 0; state.gets.length === initialGets && attempt < 40; attempt++) await new Promise((resolve) => setTimeout(resolve, 50));
		await control.locator("summary").getByText("· Off").waitFor();
		check(state.gets.length > initialGets && !state.enabled[first.id], "The peer update was not reconciled after disable.");
	});
	await run("Arabic permission feedback", { enabled: false, permission: "denied" }, async ({ target, control }) => {
		await control.getByRole("button", { name: "Enable OTP notifications" }).click();
		await control.getByText("Allow notifications in your browser or device settings to continue.").waitFor();
		await target.emulateMedia({ colorScheme: "dark" });
		await target.getByRole("button", { name: "التبديل إلى العربية" }).click();
		await control.getByText("اسمح بالإشعارات في إعدادات المتصفح أو الجهاز للمتابعة.").waitFor();
		check(await control.locator("summary").getByText("إشعارات رموز التحقق").isVisible(), "The notification control label is not translated.");
		const action = control.getByRole("button", { name: "تفعيل إشعارات رموز التحقق" });
		check(await action.isEnabled(), "The enable action remained disabled after permission was denied.");
		await target.waitForTimeout(250); // Let the theme color transition finish before measuring contrast.
		const contrast = await action.evaluate((node) => {
			const rgb = (value) => value.match(/[\d.]+/g).slice(0, 3).map(Number);
			const luminance = (values) => values.map((value) => { const v = value / 255; return v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4; }).reduce((sum, value, index) => sum + value * [0.2126, 0.7152, 0.0722][index], 0);
			const foreground = getComputedStyle(node).color;
			const background = getComputedStyle(node.closest(".devlab-inbox")).backgroundColor;
			const fg = luminance(rgb(foreground));
			const bg = luminance(rgb(background));
			return { ratio: (Math.max(fg, bg) + 0.05) / (Math.min(fg, bg) + 0.05), foreground, background, variable: getComputedStyle(node).getPropertyValue("--bs-btn-color"), hovered: node.matches(":hover"), buttonBackground: getComputedStyle(node).backgroundColor };
		});
		check(contrast.ratio >= 4.5, `The notification action's dark-mode text contrast is ${contrast.ratio.toFixed(2)}:1 (${JSON.stringify(contrast)}).`);
		await target.setViewportSize({ width: 320, height: 900 });
		check(await control.evaluate((node) => getComputedStyle(node).direction) === "rtl", "Arabic notifications are not right to left.");
		check(await target.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth && document.documentElement.getAttribute("data-bs-theme") === "dark"), "The dark notification controls overflow on mobile.");
		await target.screenshot({ path: `../otp-notification-controls-evidence/${open ? "open" : "auth"}-arabic-mobile.png` });
	});
	if (failures.length) throw new Error(JSON.stringify({ failures, passed }));
	return { result: "PASS", mode: open ? "open" : "local-account", checks: passed };
}
