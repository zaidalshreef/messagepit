/* Run only against the disposable incoming SMS fixture on ports 8050/19050. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = "http://127.0.0.1:8050";
	check(new URL(page.url()).origin === origin, "Use only the disposable incoming SMS workspace.");
	const fixture = await (await page.request.get("http://127.0.0.1:19050/fixture")).json();
	check(fixture.fixture === "mim-devlab-inbound-sms-test", "The synthetic receiver is missing.");
	const login = async (target, username, password) => {
		await target.goto(origin + "/auth/login");
		await target.getByLabel("Username").fill(username);
		await target.getByLabel("Password").fill(password);
		await target.getByRole("button", { name: "Sign in" }).click();
		await target.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
	};
	await login(page, "admin", "synthetic-inbound-admin-password");
	const call = async (method, path, data) => {
		const response = await page.request.fetch(origin + path, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic setup failed (${response.status()}).`);
		const body = await response.text();
		return body ? JSON.parse(body) : null;
	};
	await call("POST", "/api/v1/local-users", { username: "sms-viewer", password: "synthetic-viewer-password" });
	const group = await call("POST", "/api/v1/groups", { name: "Synthetic inbound SMS" });
	await call("POST", `/api/v1/groups/${group.id}/members`, { subject: "sms-viewer" });
	const project = await call("POST", `/api/v1/groups/${group.id}/projects`, { name: "Incoming tests" });
	await call("POST", `/api/v1/projects/${project.id}/members`, { subject: "sms-viewer", role: "viewer" });
	const environment = (await call("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
	const other = await call("POST", `/api/v1/groups/${group.id}/projects`, { name: "Other project" });
	const otherEnv = (await call("GET", `/api/v1/projects/${other.id}/environments`)).environments[0];
	const configured = await page.request.post("http://127.0.0.1:19050/configure", { data: { environment: environment.id } });
	check(configured.status() === 204, "Synthetic incoming policy was not configured.");
	const workspace = `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(environment.id)}`;
	await page.setViewportSize({ width: 1440, height: 1000 });
	await page.goto(origin + workspace);
	await page.getByRole("button", { name: "SMS", exact: true }).click();
	await page.getByText("Simulate incoming SMS", { exact: true }).click();
	await page.getByLabel("Sender", { exact: true }).fill("+15550001111");
	await page.getByLabel("Recipient", { exact: true }).fill("+15550002222");
	await page.getByLabel("Message", { exact: true }).fill("Synthetic incoming one");
	await page.getByLabel("Approved receiver URL").fill("http://127.0.0.1:1/unapproved");
	await page.getByRole("button", { name: "Queue simulation" }).click();
	await page.getByText("This receiver is not approved for incoming SMS in this environment.").waitFor();
	await page.getByLabel("Approved receiver URL").fill("http://127.0.0.1:19084/incoming");
	await page.getByRole("button", { name: "Queue simulation" }).click();
	await page.getByText("Simulation queued. Check callback activity for the receiver's response.").waitFor();
	await page.locator("#project-capture-detail").getByText("Simulated incoming SMS").waitFor();
	await page.getByLabel("Message", { exact: true }).fill("Synthetic incoming two");
	await page.getByLabel("Approved receiver URL").fill("https://127.0.0.1:19085/incoming");
	await page.getByRole("button", { name: "Queue simulation" }).click();
	let events = [];
	for (let n = 0; n < 100; n++) {
		events = await (await page.request.get("http://127.0.0.1:19050/events")).json();
		if (events.length === 2) break;
		await page.waitForTimeout(100);
	}
	check(events.length === 2 && events.every((event) => event.signed && event.simulated && event.params.SmsStatus === "received"), "Incoming callbacks were missing, unsigned or unlabeled.");
	check(events[0].params.Body === "Synthetic incoming one" && events[1].params.Body === "Synthetic incoming two", "Incoming message bodies changed.");
	const records = (await call("GET", `/api/v1/environments/${environment.id}/sms`)).messages;
	check(records.length === 2 && records.every((record) => record.Direction === "inbound"), "Incoming messages were not labeled.");
	const denied = await page.request.get(origin + `/api/v1/environments/${otherEnv.id}/sms/${records[0].ID}`);
	check(denied.status() === 404, "Incoming capture crossed project boundaries.");
	await page.locator("#project-capture-detail").getByText("Simulated incoming SMS").waitFor();
	const activity = page.getByRole("region", { name: "Callback activity" });
	await activity.getByRole("button", { name: "View callback activity" }).click();
	await activity.getByText("Callback sequence completed; the receiver accepted each recorded event.").waitFor();
	await activity.getByText("Received", { exact: false }).waitFor();
	await page.screenshot({ path: "inbound-sms-desktop.png" });
	const viewer = await page.context().browser().newContext();
	try {
		const target = await viewer.newPage();
		await login(target, "sms-viewer", "synthetic-viewer-password");
		await target.goto(origin + workspace);
		await target.getByRole("button", { name: "SMS", exact: true }).click();
		check(await target.getByText("Simulate incoming SMS", { exact: true }).count() === 0, "Viewer saw the write action.");
		const forbidden = await target.request.post(origin + `/api/v1/environments/${environment.id}/sms/incoming`, { headers: { Origin: origin }, data: { from: "a", to: "b", body: "c", account_id: "account", callback_url: "http://127.0.0.1:19084/incoming" } });
		check(forbidden.status() === 404, "Viewer submitted an incoming simulation.");
	} finally { await viewer.close(); }
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark" });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	await page.getByText("محاكاة رسالة نصية واردة", { exact: true }).waitFor();
	const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir }));
	check(layout.scroll <= layout.width && layout.dir === "rtl", "Arabic incoming SMS form overflowed.");
	await page.getByText("محاكاة رسالة نصية واردة", { exact: true }).scrollIntoViewIfNeeded();
	await page.screenshot({ path: "inbound-sms-mobile.png" });
	return { result: "PASS", checks: ["HTTP and HTTPS", "signed incoming messages", "approved destination", "viewer denial", "project isolation", "Arabic mobile"] };
}
