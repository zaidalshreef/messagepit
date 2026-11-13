/* Run only after scoped-twilio-callback.browser.js in the disposable callback fixture. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = "http://127.0.0.1:8048";
	check(new URL(page.url()).origin === origin, "Use only the disposable callback workspace.");
	const fixture = await (await page.request.get("http://127.0.0.1:19048/fixture")).json();
	check(fixture.fixture === "mim-devlab-scoped-callback-test", "The synthetic receiver is missing.");
	await page.goto(origin + "/workspace");
	await page.evaluate(() => localStorage.removeItem("mim-devlab-locale"));
	await page.reload();
	const call = async (method, path, data) => {
		const response = await page.request.fetch(origin + path, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic workspace request failed (${response.status()}).`);
		const body = await response.text();
		return body ? JSON.parse(body) : null;
	};
	const group = (await call("GET", "/api/v1/groups")).groups.find((item) => item.name === "Synthetic callback group");
	const projects = (await call("GET", `/api/v1/groups/${group.id}/projects`)).projects;
	const project = projects.find((item) => item.name === "Approved callback project");
	const other = projects.find((item) => item.name === "Other project");
	const environment = (await call("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
	const otherEnvironment = (await call("GET", `/api/v1/projects/${other.id}/environments`)).environments[0];
	const base = `/api/v1/environments/${environment.id}/sms`;
	const messages = (await call("GET", base)).messages.filter((item) => item.Body === "Synthetic code 123456");
	check(messages.length === 2, "Seeded callback messages are missing.");
	for (const message of messages) {
		let report;
		for (let n = 0; n < 50; n++) {
			report = await call("GET", `${base}/${message.ID}/callback`);
			if (report.state === "completed") break;
			await page.waitForTimeout(100);
		}
		check(report.state === "completed" && report.attempts.length === 3 && report.attempts.every((item) => item.outcome === "accepted"), "A completed callback report was missing.");
		check(!/123456|15550001111|19080|19081/.test(JSON.stringify(report)), "A report exposed callback or message data.");
	}
	const token = await call("POST", `/api/v1/environments/${environment.id}/tokens`, { name: "Synthetic report sender", role: "developer", ttl_seconds: 3600 });
	const suffix = Date.now().toString(36);
	const noCallbackBody = `Synthetic without callback report ${suffix}`;
	const noCallback = await page.request.post("http://127.0.0.1:8248/2010-04-01/Accounts/ACsynthetic/Messages.json", {
		headers: { Authorization: `Basic ${Buffer.from(`ACsynthetic:${token.secret}`).toString("base64")}` },
		form: { From: "+15550001111", To: "+15552223333", Body: noCallbackBody },
	});
	check(noCallback.status() === 201, "Could not capture a synthetic message without callback.");
	await page.setViewportSize({ width: 1440, height: 1000 });
	await page.goto(origin + `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(environment.id)}`);
	await page.getByRole("button", { name: "SMS", exact: true }).click();
	const completedMessage = page.getByRole("button", { name: /Synthetic code 123456/ }).first();
	const absentMessage = page.getByRole("button", { name: new RegExp(noCallbackBody) });
	await completedMessage.click();
	let activity = page.getByRole("region", { name: "Callback activity" });
	await activity.getByRole("button", { name: "View callback activity" }).click();
	await activity.getByText("Callback sequence completed; the receiver accepted each recorded event.").waitFor();
	check((await activity.locator("li").count()) === 3, "The callback attempts were not displayed.");
	await page.screenshot({ path: "callback-report-desktop.png" });
	await absentMessage.click();
	activity = page.getByRole("region", { name: "Callback activity" });
	check((await activity.getByText("Callback sequence completed; the receiver accepted each recorded event.").count()) === 0, "Previous report remained after changing messages.");
	await activity.getByRole("button", { name: "View callback activity" }).click();
	await activity.getByText(/No callback activity was recorded/).waitFor();
	await page.route("**/callback", (route) => route.fulfill({ status: 500, body: "synthetic failure" }));
	await activity.getByRole("button", { name: "Refresh callback activity" }).click();
	await activity.getByText("Unable to load callback activity. Try again.").waitFor();
	await page.unroute("**/callback");
	await page.route("**/callback", (route) => route.fulfill({ json: { state: "constructor", attempts: [{ status: "<img src=x onerror=alert(1)>", outcome: "__proto__", attempt: 1, http_status: 204 }] } }));
	await activity.getByRole("button", { name: "View callback activity" }).click();
	await activity.getByText("Unknown callback status.").waitFor();
	check((await activity.getByText(/Unknown event/).count()) === 1 && (await activity.locator("img, script").count()) === 0, "Unexpected callback data became active content.");
	await page.unroute("**/callback");
	await completedMessage.click();
	activity = page.getByRole("region", { name: "Callback activity" });
	let release;
	let entered;
	const blocked = new Promise((resolve) => { release = resolve; });
	const started = new Promise((resolve) => { entered = resolve; });
	const handler = async (route) => {
		entered();
		await blocked;
		try { await route.fulfill({ json: { state: "completed", attempts: [] } }); } catch { /* request was cancelled */ }
	};
	await page.route("**/callback", handler);
	await activity.getByRole("button", { name: "View callback activity" }).click();
	await started;
	await absentMessage.click();
	release();
	await page.unroute("**/callback", handler);
	await page.waitForTimeout(100);
	activity = page.getByRole("region", { name: "Callback activity" });
	check((await activity.getByText("Callback sequence completed; the receiver accepted each recorded event.").count()) === 0, "An in-flight report leaked into another message.");
	await completedMessage.click();
	activity = page.getByRole("region", { name: "Callback activity" });
	await activity.getByRole("button", { name: "View callback activity" }).click();
	await activity.getByText("Callback sequence completed; the receiver accepted each recorded event.").waitFor();
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark" });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	await page.getByText("اكتمل تسلسل طلبات الاستدعاء؛ قَبِل المستقبِل كل حدث مسجل.").waitFor();
	const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir }));
	check(layout.scroll <= layout.width && layout.dir === "rtl", "Arabic mobile callback layout overflowed.");
	await page.screenshot({ path: "callback-report-mobile.png" });
	const viewerName = `callback-viewer-${suffix}`;
	await call("POST", "/api/v1/local-users", { username: viewerName, password: "synthetic-callback-viewer-password" });
	await call("POST", `/api/v1/groups/${group.id}/members`, { subject: viewerName });
	await call("POST", `/api/v1/projects/${project.id}/members`, { subject: viewerName, role: "viewer" });
	const viewer = await page.context().browser().newContext();
	try {
		const target = await viewer.newPage();
		await target.goto(origin + "/auth/login");
		await target.getByLabel("Username").fill(viewerName);
		await target.getByLabel("Password").fill("synthetic-callback-viewer-password");
		await target.getByRole("button", { name: "Sign in" }).click();
		await target.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
		check((await target.request.get(origin + `${base}/${messages[0].ID}/callback`)).status() === 200, "Authorized viewer could not read callback activity.");
		check((await target.request.get(origin + `/api/v1/environments/${otherEnvironment.id}/sms/${messages[0].ID}/callback`)).status() === 404, "Callback activity crossed environments.");
	} finally {
		await viewer.close();
	}
	return { result: "PASS", checks: ["real callback reports", "unrecorded and error states", "stale request cancellation", "viewer isolation", "Arabic mobile"] };
}
