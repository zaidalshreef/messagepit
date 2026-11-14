/* Run only against disposable workspaces on 8077/8177, 8078/8178 or 8079/8179. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(["http://127.0.0.1:8077", "http://127.0.0.1:8078", "http://127.0.0.1:8079"].includes(origin), "Use only a disposable scheduled-email workspace.");
	const local = origin.endsWith(":8078"), standalone = origin.endsWith(":8079");
	const mode = standalone ? "standalone" : local ? "local" : "open";
	const errors = [];
	page.on("pageerror", (error) => errors.push(error.message));
	const login = async (target, username, password) => {
		await target.goto(origin + "/auth/login");
		await target.getByLabel("Username").fill(username);
		await target.getByLabel("Password").fill(password);
		await target.getByRole("button", { name: "Sign in" }).click();
		await target.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
	};
	if (local) await login(page, "admin", "synthetic-scheduled-admin-password");
	const api = async (method, path, data) => {
		const response = await page.request.fetch(origin + path, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic management request returned ${response.status()}.`);
		const text = await response.text();
		return text ? JSON.parse(text) : null;
	};
	let group, project, environment, other;
	const headers = {};
	if (!standalone) {
		group = await api("POST", "/api/v1/groups", { name: "Scheduled browser group" });
		project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "Scheduled browser project" });
		const otherProject = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "Other project" });
		environment = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
		other = (await api("GET", `/api/v1/projects/${otherProject.id}/environments`)).environments[0];
		if (local) {
			const token = await api("POST", `/api/v1/environments/${environment.id}/tokens`, { name: "browser writer", role: "developer", ttl_seconds: 3600 });
			headers.Authorization = `Basic ${Buffer.from(`api:${token.secret}`).toString("base64")}`;
			await api("POST", "/api/v1/local-users", { username: "scheduled-viewer", password: "synthetic-scheduled-viewer-password" });
			await api("POST", `/api/v1/groups/${group.id}/members`, { subject: "scheduled-viewer" });
			await api("POST", `/api/v1/projects/${project.id}/members`, { subject: "scheduled-viewer", role: "viewer" });
		} else headers["X-DevLab-Environment"] = environment.id;
	}
	const port = standalone ? 8179 : local ? 8178 : 8177;
	const send = async (subject, selectedHeaders = headers, batch = false) => {
		const boundary = "DevLabScheduledBrowserBoundary";
		const fields = [["from", "sender@example.test"], ["to", batch ? "recipient@example.test,second@example.test" : "recipient@example.test"], ["subject", subject], ["text", "Synthetic private body"], ["o:deliverytime", new Date(Date.now() + 300000).toUTCString()]];
		if (batch) fields.push(["recipient-variables", '{"recipient@example.test":{},"second@example.test":{}}']);
		const body = fields.map(([name, value]) => `--${boundary}\r\nContent-Disposition: form-data; name="${name}"\r\n\r\n${value}\r\n`).join("") + `--${boundary}--\r\n`;
		const response = await page.request.post(`http://127.0.0.1:${port}/v3/example.test/messages`, { headers: { ...selectedHeaders, "Content-Type": `multipart/form-data; boundary=${boundary}` }, data: body });
		check(response.status() === 200 && response.headers()["x-mim-devlab-scheduled-id"], "Synthetic scheduled email was not accepted.");
		return response.headers()["x-mim-devlab-scheduled-id"];
	};
	await send("Scheduled browser first");
	const secondID = await send("Scheduled browser second", headers, true);
	if (!standalone && !local) await send("Other project private", { "X-DevLab-Environment": other.id });
	const queuePath = standalone ? "/api/v1/scheduled-emails" : `/api/v1/environments/${environment.id}/scheduled-emails`;
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.emulateMedia({ colorScheme: "light", reducedMotion: "reduce" });
	const workspace = standalone ? "/" : `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(environment.id)}`;
	await page.goto(origin + workspace);
	const tabs = page.getByRole("group", { name: standalone ? "Email workspace" : "Environment workspace" });
	await tabs.getByRole("button", { name: "Scheduled emails", exact: true }).click();
	const queue = page.locator('section[aria-labelledby="scheduled-email-title"]');
	await queue.getByText("Scheduled browser first", { exact: true }).waitFor();
	check(await queue.getByText("Scheduled browser second", { exact: true }).isVisible(), "A pending email was missing.");
	check(!(await queue.innerText()).includes("Synthetic private body") && !(await queue.innerText()).includes("Other project private"), "Queue exposed email content or another project.");
	check(await queue.getByText("These test messages will appear in the inbox at their scheduled time. No email is delivered.").isVisible(), "Queue did not explain local capture.");
	if (local) {
		const viewer = await page.context().browser().newContext();
		try {
			const target = await viewer.newPage();
			await login(target, "scheduled-viewer", "synthetic-scheduled-viewer-password");
			await target.goto(origin + workspace);
			await target.getByRole("button", { name: "Scheduled emails", exact: true }).click();
			const readOnly = target.getByRole("region", { name: "Scheduled emails", exact: true });
			await readOnly.getByText("Scheduled browser first", { exact: true }).waitFor();
			check(await readOnly.getByRole("button", { name: /Cancel scheduled email/ }).count() === 0, "Viewer was shown cancellation controls.");
			const denied = await target.request.delete(origin + queuePath + "/" + secondID, { headers: { Origin: origin } });
			check(denied.status() === 404, "Viewer could cancel a scheduled email.");
		} finally { await viewer.close(); }
	}
	await page.screenshot({ path: `../scheduled-email-evidence/${mode}-desktop.png` });
	let release, waiting, complete, refreshCompleted;
	if (mode === "open") {
		let armed = true;
		const intercepted = new Promise((resolve) => { waiting = resolve; });
		refreshCompleted = new Promise((resolve) => { complete = resolve; });
		await page.route("**/scheduled-emails", async (route) => {
			if (armed && route.request().method() === "GET") {
				armed = false;
				const response = await route.fetch();
				waiting();
				await new Promise((resolve) => { release = resolve; });
				await route.fulfill({ response });
				complete();
			} else await route.continue();
		});
		await Promise.race([intercepted, new Promise((_, reject) => setTimeout(() => reject(new Error("Scheduled refresh was not observed.")), 8000))]);
	}
	const firstCancel = queue.getByRole("button", { name: "Cancel scheduled email: Scheduled browser first" });
	await firstCancel.focus();
	await page.keyboard.press("Enter");
	const keep = queue.getByRole("button", { name: "Keep", exact: true });
	check(await keep.evaluate((button) => document.activeElement === button), "Opening confirmation lost keyboard focus.");
	await page.keyboard.press("Enter");
	check(await firstCancel.evaluate((button) => document.activeElement === button), "Keeping the email lost keyboard focus.");
	await page.keyboard.press("Enter");
	await queue.getByRole("button", { name: "Cancel email", exact: true }).click();
	await queue.getByRole("status").filter({ hasText: "Scheduled email canceled." }).waitFor();
	if (release) { release(); await refreshCompleted; await page.unroute("**/scheduled-emails"); await page.waitForTimeout(400); }
	check(await queue.getByText("Scheduled browser first", { exact: true }).count() === 0, "An old refresh restored a canceled email.");
	check(await queue.getByRole("button", { name: "Refresh" }).evaluate((button) => document.activeElement === button), "Focus did not return to refresh after cancellation.");
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark", reducedMotion: "reduce" });
	const arabic = page.getByRole("button", { name: "التبديل إلى العربية" });
	if (await arabic.isVisible()) {
		await arabic.click();
		await queue.getByRole("heading", { name: "الرسائل المجدولة" }).waitFor();
		const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
		check(layout.scroll <= layout.width && layout.dir === "rtl" && layout.theme === "dark", "Arabic dark queue overflows or has the wrong direction.");
		check(await queue.getAttribute("dir") === "rtl" && await queue.getAttribute("lang") === "ar", "Queue did not use Arabic direction and language.");
		check(await queue.getByText("عدد الرسائل: 2", { exact: false }).isVisible(), "Arabic batch count is missing or incorrect.");
		const contrast = async (element) => element.evaluate((node) => {
			const foreground = getComputedStyle(node).color;
			let ancestor = node, background = "transparent";
			while (ancestor) {
				const color = getComputedStyle(ancestor).backgroundColor;
				if (color !== "rgba(0, 0, 0, 0)" && color !== "transparent") { background = color; break; }
				ancestor = ancestor.parentElement;
			}
			const luminance = (value) => {
				const channels = value.match(/[\d.]+/g).slice(0, 3).map(Number).map((channel) => {
					const c = channel / 255;
					return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
				});
				return 0.2126 * channels[0] + 0.7152 * channels[1] + 0.0722 * channels[2];
			};
			const a = luminance(foreground), b = luminance(background);
			return (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05);
		});
		await page.mouse.move(1, 1);
		check(await contrast(queue.getByRole("button", { name: /إلغاء الرسالة المجدولة: Scheduled browser second/ })) >= 4.5, "Dark cancel text has insufficient contrast.");
		await page.route("**/scheduled-emails", async (route) => {
			const response = await route.fetch();
			const body = await response.json();
			for (const item of body.scheduled) item.attempts = 1;
			await route.fulfill({ response, json: body });
		});
		await queue.locator(".devlab-inbox-toolbar button").click();
		const retry = queue.getByText("تعذّر الالتقاط. ستُعاد المحاولة.");
		await retry.waitFor();
		check(await contrast(retry) >= 4.5, "Dark retry text has insufficient contrast.");
		await page.unroute("**/scheduled-emails");
	}
	const clipped = await queue.evaluate((card) => {
		const bounds = card.getBoundingClientRect();
		return [...card.querySelectorAll(".devlab-scheduled-row strong, .devlab-scheduled-row time, .devlab-scheduled-row code")].some((element) => {
			const range = document.createRange();
			range.selectNodeContents(element);
			return [...range.getClientRects()].some((rect) => rect.left < bounds.left - 1 || rect.right > bounds.right + 1);
		});
	});
	check(!clipped, "Scheduled email text is clipped outside its mobile card.");
	await queue.scrollIntoViewIfNeeded();
	await page.screenshot({ path: `../scheduled-email-evidence/${mode}-mobile.png` });
	if (await page.getByRole("button", { name: "Switch to English" }).isVisible()) await page.getByRole("button", { name: "Switch to English" }).click();
	await api("DELETE", `${queuePath}/${secondID}`);
	await queue.getByRole("button", { name: "Cancel scheduled email: Scheduled browser second" }).click();
	await queue.getByRole("button", { name: "Cancel email", exact: true }).click();
	await queue.getByRole("alert").getByText("This email is no longer pending. Refresh the list.").waitFor();
	await queue.getByRole("button", { name: "Refresh" }).click();
	await queue.getByRole("heading", { name: "No scheduled emails" }).waitFor();
	check(errors.length === 0, `Browser exception: ${errors.join(", ")}`);
	return { result: "PASS", mode, checks: ["pending queue", "local simulation notice", "keyboard cancellation", "stale refresh", "cancellation conflict and recovery", "viewer permissions", "responsive view"] };
}
