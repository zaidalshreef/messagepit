/* Run only against the disposable incoming email fixture on ports 8052/8152/19052. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = "http://127.0.0.1:8052";
	check(new URL(page.url()).origin === origin, "Use only the disposable incoming email workspace.");
	const fixture = await (await page.request.get("http://127.0.0.1:19052/fixture")).json();
	check(fixture.fixture === "mim-devlab-inbound-email-test", "The synthetic receiver is missing.");
	const login = async (target, username, password) => {
		await target.goto(origin + "/auth/login");
		await target.getByLabel("Username").fill(username);
		await target.getByLabel("Password").fill(password);
		await target.getByRole("button", { name: "Sign in" }).click();
		await target.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
	};
	await login(page, "admin", "synthetic-incoming-email-admin-password");
	const call = async (method, path, data) => {
		const response = await page.request.fetch(origin + path, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic workspace request failed (${response.status()}).`);
		const body = await response.text();
		return body ? JSON.parse(body) : null;
	};
	await call("POST", "/api/v1/local-users", { username: "email-viewer", password: "synthetic-viewer-password" });
	const group = await call("POST", "/api/v1/groups", { name: "Synthetic incoming email" });
	await call("POST", `/api/v1/groups/${group.id}/members`, { subject: "email-viewer" });
	const project = await call("POST", `/api/v1/groups/${group.id}/projects`, { name: "Incoming email tests" });
	await call("POST", `/api/v1/projects/${project.id}/members`, { subject: "email-viewer", role: "viewer" });
	const environment = (await call("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
	const token = await call("POST", `/api/v1/environments/${environment.id}/tokens`, { name: "Synthetic sender", role: "developer", ttl_seconds: 3600 });
	const other = await call("POST", `/api/v1/groups/${group.id}/projects`, { name: "Other project" });
	const otherEnv = (await call("GET", `/api/v1/projects/${other.id}/environments`)).environments[0];
	const configured = await page.request.post("http://127.0.0.1:19052/configure", { data: { environment: environment.id } });
	check(configured.status() === 204, "Synthetic incoming email policy was not configured.");
	const mime = [
		"From: Synthetic Sender <sender@example.test>", "To: team+42@example.test", "Subject: Synthetic incoming email",
		"MIME-Version: 1.0", 'Content-Type: multipart/mixed; boundary="fixture"', "",
		"--fixture", "Content-Type: text/plain; charset=utf-8", "", "Private synthetic body مرحبا",
		"--fixture", "Content-Type: application/octet-stream", 'Content-Disposition: attachment; filename="sample.bin"', "Content-Transfer-Encoding: base64", "", "AAH+/w==",
		"--fixture", "Content-Type: text/plain; charset=iso-8859-1", 'Content-Disposition: attachment; filename="cafe.txt"', "Content-Transfer-Encoding: base64", "", "Y2Fm6Q==", "--fixture--", "",
	].join("\r\n");
	const captured = await page.request.post("http://127.0.0.1:8152/v3/example.test/messages.mime", {
		headers: { Authorization: "Basic " + Buffer.from(`api:${token.secret}`).toString("base64") },
		multipart: { to: "team+42@example.test", message: { name: "message.eml", mimeType: "message/rfc822", buffer: Buffer.from(mime) } },
	});
	check(captured.status() === 200, `Email capture failed (${captured.status()}).`);
	const base = `/api/v1/environments/${environment.id}/messages`;
	const records = (await call("GET", base)).messages;
	check(records.length === 1, "Expected one captured email.");
	const path = `${base}/${records[0].ID}/incoming`;
	const workspace = `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(environment.id)}`;
	await page.setViewportSize({ width: 1440, height: 1000 });
	await page.goto(origin + workspace);
	await page.getByRole("button", { name: /Synthetic incoming email/ }).click();
	await page.getByText("Simulate incoming email", { exact: true }).click();
	check(await page.getByLabel("Original recipient").inputValue() === "team+42@example.test", "The captured recipient was not offered.");
	await page.getByLabel("Approved receiver URL").fill("http://127.0.0.1:1/unapproved");
	await page.getByRole("button", { name: "Queue simulation" }).click();
	await page.getByText("This receiver is not approved for incoming email in this environment.").waitFor();
	await page.getByLabel("Approved receiver URL").fill("http://127.0.0.1:19086/incoming");
	await page.getByRole("button", { name: "Queue simulation" }).click();
	await page.getByText("Simulation queued. Check callback activity for the receiver's response.").waitFor();
	await page.getByLabel("Approved receiver URL").fill("https://127.0.0.1:19087/incoming");
	await page.getByRole("button", { name: "Queue simulation" }).click();
	let events = [];
	for (let n = 0; n < 100; n++) {
		events = await (await page.request.get("http://127.0.0.1:19052/events")).json();
		if (events.length === 2) break;
		await page.waitForTimeout(100);
	}
	check(events.length === 2 && events.every((event) => event.simulated), "Incoming email callbacks were missing or unlabeled.");
	check(new Set(events.map((event) => event.protocol)).size === 2, "HTTP and HTTPS receivers were not both exercised.");
	for (const event of events) {
		const message = event.payload;
		check(message.OriginalRecipient === "team+42@example.test" && message.MailboxHash === "42" && message.TextBody.includes("Private synthetic body مرحبا"), "Parsed incoming fields changed.");
		const files = Object.fromEntries(message.Attachments.map((part) => [part.Name, part.Content]));
		check(message.Attachments.length === 2 && files["sample.bin"] === "AAH+/w==" && files["cafe.txt"] === "Y2Fm6Q==", "Attachment bytes changed.");
		check(message.Attachments.find((part) => part.Name === "cafe.txt").ContentType.includes("charset=iso-8859-1"), "Attachment charset was lost.");
	}
	const activity = page.getByRole("region", { name: "Callback activity" });
	await activity.getByRole("button", { name: "View callback activity" }).click();
	await activity.getByText("Incoming email", { exact: false }).first().waitFor();
	const report = await call("GET", `${base}/${records[0].ID}/callback`);
	check(report.total === 2 && !/team\+42|19086|19087|Private synthetic/.test(JSON.stringify(report)), "Callback activity exposed private data or missed a sequence.");
	const denied = await page.request.post(origin + `/api/v1/environments/${otherEnv.id}/messages/${records[0].ID}/incoming`, { headers: { Origin: origin }, data: { recipient: "other@example.test", callback_url: "http://127.0.0.1:19086/incoming" } });
	check(denied.status() === 404, "Incoming email crossed project boundaries.");
	await page.getByText("Simulate incoming email", { exact: true }).scrollIntoViewIfNeeded();
	await page.screenshot({ path: "incoming-email-desktop.png" });
	const viewer = await page.context().browser().newContext();
	try {
		const target = await viewer.newPage();
		await login(target, "email-viewer", "synthetic-viewer-password");
		await target.goto(origin + workspace);
		await target.getByRole("button", { name: /Synthetic incoming email/ }).click();
		check(await target.getByText("Simulate incoming email", { exact: true }).count() === 0, "Viewer saw the write action.");
		const forbidden = await target.request.post(origin + path, { headers: { Origin: origin }, data: { recipient: "receiver@example.test", callback_url: "http://127.0.0.1:19086/incoming" } });
		check(forbidden.status() === 404, "Viewer submitted an incoming simulation.");
	} finally { await viewer.close(); }
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark" });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	await page.getByText("محاكاة بريد إلكتروني وارد", { exact: true }).waitFor();
	const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir }));
	check(layout.scroll <= layout.width && layout.dir === "rtl", "Arabic incoming email form overflowed.");
	await page.getByText("محاكاة بريد إلكتروني وارد", { exact: true }).scrollIntoViewIfNeeded();
	await page.screenshot({ path: "incoming-email-mobile.png" });
	return { result: "PASS", checks: ["HTTP and HTTPS", "parsed attachments", "approved destination", "viewer denial", "project isolation", "Arabic mobile"] };
}
