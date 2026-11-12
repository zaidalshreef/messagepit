/* Run against an isolated local-account instance on loopback ports 8040/1841. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(origin === "http://127.0.0.1:8040", "This test requires the isolated instance on port 8040.");
	const login = async (target, user, password) => {
		await target.goto(origin + "/auth/login");
		await target.getByLabel("Username").fill(user);
		await target.getByLabel("Password").fill(password);
		await target.getByRole("button", { name: "Sign in" }).click();
		await target.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
	};
	await page.setViewportSize({ width: 1440, height: 900 });
	await login(page, "admin", "synthetic-body-admin-password");
	const call = async (method, path, data) => {
		const response = await page.request.fetch(origin + path, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic setup failed (${response.status()}).`);
		const text = await response.text();
		return text ? JSON.parse(text) : null;
	};
	await call("POST", "/api/v1/local-users", { username: "body-viewer", password: "synthetic-body-viewer-password" });
	const group = await call("POST", "/api/v1/groups", { name: "Binary webhook test" });
	await call("POST", `/api/v1/groups/${group.id}/members`, { subject: "body-viewer" });
	const projects = [];
	for (const name of ["Visible binary", "Hidden binary"]) {
		const project = await call("POST", `/api/v1/groups/${group.id}/projects`, { name });
		if (!projects.length) await call("POST", `/api/v1/projects/${project.id}/members`, { subject: "body-viewer", role: "viewer" });
		const environment = (await call("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
		const writer = await call("POST", `/api/v1/environments/${environment.id}/tokens`, { name: "Synthetic binary", role: "developer", ttl_seconds: 3600 });
		projects.push({ project, environment, secret: writer.secret });
	}
	const binary = Buffer.from([255, 0, 128, 60, 115, 99, 114, 105, 112, 116, 62, 254]);
	const controls = Buffer.from([0, 1, 65, 127]);
	const capture = async (method, path, secret, body = binary) => {
		const response = await page.request.fetch("http://127.0.0.1:1841" + path, { method, data: body, headers: { Authorization: `Bearer ${secret}`, "Proxy-Authorization": "Basic synthetic-proxy-marker", "Content-Type": "text/html" } });
		check(response.status() === 200, `Synthetic ${method} capture failed.`);
	};
	await capture("POST", "/binary/visible", projects[0].secret);
	await capture("OPTIONS", "/binary/options", projects[0].secret);
	await capture("GET", "/binary/get-body", projects[0].secret);
	await capture("POST", "/binary/controls", projects[0].secret, controls);
	await capture("POST", "/binary/hidden", projects[1].secret);
	const base = (entry) => `/api/v1/environments/${entry.environment.id}/webhooks`;
	const first = (await call("GET", base(projects[0]))).messages;
	const second = (await call("GET", base(projects[1]))).messages;
	const visible = first.find((item) => item.Path === "/binary/visible");
	const options = first.find((item) => item.Path === "/binary/options");
	const getBody = first.find((item) => item.Path === "/binary/get-body");
	const controlBody = first.find((item) => item.Path === "/binary/controls");
	const hidden = second.find((item) => item.Path === "/binary/hidden");
	const detail = await call("GET", `${base(projects[0])}/${visible.ID}`);
	check(detail.BodyIsUTF8 === false, "Binary webhook was reported as valid UTF-8.");
	check((await call("GET", `${base(projects[0])}/${controlBody.ID}`)).BodyIsUTF8 === true, "Valid UTF-8 control bytes were misclassified.");
	check(!Object.keys(detail.Headers).some((name) => ["authorization", "cookie", "proxy-authorization"].includes(name.toLowerCase())), "Capture retained a credential header.");
	check((await call("GET", `${base(projects[0])}?query=synthetic-proxy-marker`)).total === 0, "Credential header remained searchable.");

	const replayed = [];
	await page.route(origin + "/__synthetic_replay", async (route) => {
		replayed.push({ method: route.request().method(), body: route.request().postDataBuffer() });
		await route.fulfill({ status: 200, body: "ok" });
	});
	const replay = async (id) => {
		await page.goto(origin + `/webhooks/view/${id}`);
		await page.getByPlaceholder("https://your-service/webhook").fill(origin + "/__synthetic_replay");
		await page.getByRole("button", { name: /Replay/ }).click();
		await page.locator(".text-success").filter({ hasText: "200" }).waitFor({ timeout: 5000 });
	};
	await replay(visible.ID);
	check(replayed.length === 1 && replayed[0].method === "POST" && replayed[0].body?.equals(binary), "Replay changed the original binary POST body.");
	await replay(options.ID);
	check(replayed.length === 2 && replayed[1].method === "OPTIONS" && replayed[1].body?.equals(binary), "Replay changed the original binary OPTIONS body.");
	const blockedPath = origin + `/api/v1/webhook/${options.ID}/body`;
	await page.route(blockedPath, (route) => route.fulfill({ status: 503, body: "unavailable" }));
	await page.getByRole("button", { name: /Replay/ }).click();
	await page.getByText("Unable to load the original webhook body.", { exact: true }).waitFor();
	check(replayed.length === 2, "Replay was sent after the original body could not be read.");
	await page.unroute(blockedPath);
	let release;
	let started;
	const held = new Promise((resolve) => { release = resolve; });
	const loading = new Promise((resolve) => { started = resolve; });
	await page.route(blockedPath, async (route) => { started(); await held; try { await route.continue(); } catch { /* The request may have been cancelled. */ } });
	await page.getByRole("button", { name: /Replay/ }).click();
	await Promise.race([loading, new Promise((_, reject) => setTimeout(() => reject(new Error("Original body request did not start.")), 5000))]);
	await page.locator("#WebhookList").getByRole("link").filter({ hasText: "/binary/visible" }).click();
	release();
	await page.waitForTimeout(300);
	check(replayed.length === 2, "A replay was sent after changing the selected webhook.");
	await page.unrouteAll();
	await page.goto(origin + `/webhooks/view/${getBody.ID}`);
	await page.getByText("Browser replay cannot send a body with GET or HEAD.", { exact: true }).waitFor();
	await page.getByPlaceholder("https://your-service/webhook").fill(origin + "/__synthetic_replay");
	check(await page.getByRole("button", { name: /Replay/ }).isDisabled(), "GET with a body could be replayed without its bytes.");

	const viewer = await page.context().browser().newContext();
	try {
		const target = await viewer.newPage();
		await login(target, "body-viewer", "synthetic-body-viewer-password");
		const denied = await target.request.get(origin + `${base(projects[1])}/${hidden.ID}/body`);
		check(denied.status() === 404 && !(await denied.body()).equals(binary), "A viewer downloaded another project's body.");
		await target.goto(origin + `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(projects[0].project.id)}&environment=${encodeURIComponent(projects[0].environment.id)}`);
		await target.getByRole("button", { name: "Webhooks", exact: true }).click();
		const binaryRow = target.getByRole("button", { name: /POST \/binary\/visible/ });
		check((await binaryRow.innerText()).includes("Preview unavailable"), "Binary snippet was shown as altered text.");
		await binaryRow.click();
		const region = target.locator("#project-capture-detail");
		await region.getByText("This body contains bytes that cannot be displayed as text.", { exact: true }).waitFor();
		check((await region.getByRole("region", { name: "Request body" }).count()) === 0, "Binary bytes were shown as altered text.");
		const downloadPromise = target.waitForEvent("download");
		await region.getByRole("link", { name: "Download body", exact: true }).click();
		const download = await downloadPromise;
		const chunks = [];
		for await (const chunk of await download.createReadStream()) chunks.push(chunk);
		check(download.suggestedFilename() === "webhook-body.bin" && Buffer.concat(chunks).equals(binary), "The downloaded body changed its bytes.");
		const controlRow = target.getByRole("button", { name: /POST \/binary\/controls/ });
		check((await controlRow.innerText()).includes("Preview unavailable"), "Control bytes were shown as a text preview.");
		await controlRow.click();
		await region.getByText("This body contains bytes that cannot be displayed as text.", { exact: true }).waitFor();
		const controlDownloadPromise = target.waitForEvent("download");
		await region.getByRole("link", { name: "Download body", exact: true }).click();
		const controlDownload = await controlDownloadPromise;
		const controlChunks = [];
		for await (const chunk of await controlDownload.createReadStream()) controlChunks.push(chunk);
		check(Buffer.concat(controlChunks).equals(controls), "Control bytes changed in the download.");
		await target.setViewportSize({ width: 320, height: 900 });
		await target.emulateMedia({ colorScheme: "dark" });
		await target.getByRole("button", { name: "التبديل إلى العربية" }).click();
		await region.getByText("يحتوي هذا المحتوى على بايتات لا يمكن عرضها كنص.", { exact: true }).waitFor();
		const layout = await target.evaluate(() => ({ width: document.documentElement.clientWidth, scrollWidth: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
		check(layout.scrollWidth <= layout.width && layout.dir === "rtl" && layout.theme === "dark", "Mobile binary inspection layout failed.");
	} finally {
		await viewer.close();
	}
	return { result: "PASS", checks: ["binary and control-byte downloads", "project denial", "binary POST and OPTIONS replay", "GET body guard", "read failure", "selection cancellation", "mobile Arabic dark"] };
}
