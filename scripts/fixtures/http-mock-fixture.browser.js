/* Run only against disposable workspaces on 8077/8377 or 8078/8378. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(["http://127.0.0.1:8077", "http://127.0.0.1:8078"].includes(origin), "Use only a disposable mock workspace.");
	const open = origin.endsWith(":8077");
	const errors = [];
	page.on("pageerror", (error) => errors.push(error.message));
	const login = async (target, username, password) => {
		await target.goto(origin + "/auth/login");
		await target.getByLabel("Username").fill(username);
		await target.getByLabel("Password").fill(password);
		await target.getByRole("button", { name: "Sign in", exact: true }).click();
		await target.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
	};
	if (!open) await login(page, "admin", "synthetic-mock-admin-password");
	const api = async (method, path, data) => {
		const response = await page.request.fetch(origin + path, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic setup failed (${response.status()}).`);
		const body = await response.text();
		return body ? JSON.parse(body) : null;
	};
	if (!open) await api("POST", "/api/v1/local-users", { username: "fixture-viewer", password: "synthetic-viewer-password" });
	const group = await api("POST", "/api/v1/groups", { name: "Synthetic fixtures" });
	if (!open) await api("POST", `/api/v1/groups/${group.id}/members`, { subject: "fixture-viewer" });
	const projects = [];
	for (const name of ["Source", "Destination", "Private"]) {
		const project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name });
		if (!open && name !== "Private") await api("POST", `/api/v1/projects/${project.id}/members`, { subject: "fixture-viewer", role: "viewer" });
		const environment = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
		projects.push({ project, environment, endpoint: `/api/v1/environments/${environment.id}/mock-rules` });
	}
	const [source, destination, privateProject] = projects;
	await api("POST", source.endpoint, { method: "POST", path: "/orders", status: 202, content_type: "application/json", body: '{"accepted":true}', headers: [{ name: "X-Example", value: "one" }, { name: "X-Example", value: "two" }] });
	await api("POST", source.endpoint, { method: "GET", path: "/health", status: 503, content_type: "text/plain", body: "offline" });
	const workspace = ({ project, environment }) => `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(environment.id)}`;
	const openMocks = async (target, project) => {
		await target.goto(origin + workspace(project));
		await target.getByRole("button", { name: "API mocks", exact: true }).click();
		await target.getByRole("button", { name: "Export fixture", exact: true }).waitFor({ state: "visible" });
		await target.getByText("Fixtures include response bodies and headers.", { exact: false }).waitFor();
	};
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.emulateMedia({ colorScheme: "light", reducedMotion: "reduce" });
	await openMocks(page, source);
	await page.getByText("/orders", { exact: true }).waitFor();
	const [download] = await Promise.all([page.waitForEvent("download"), page.getByRole("button", { name: "Export fixture", exact: true }).click()]);
	check(download.suggestedFilename() === "devlab-mocks.json", "Export used an unexpected filename.");
	const downloadedPath = await download.path();
	let contents = "";
	for await (const chunk of await download.createReadStream()) contents += chunk.toString();
	const fixture = JSON.parse(contents);
	check(fixture.version === 1 && fixture.rules.length === 2, "Exported file has incorrect rules.");
	check(fixture.rules.every((rule) => !("id" in rule) && !("created_at" in rule) && !("environment_id" in rule)), "Export leaked source identifiers.");
	await openMocks(page, destination);
	await page.getByLabel("Fixture file").setInputFiles(downloadedPath);
	await page.getByRole("button", { name: "Import fixture", exact: true }).click();
	await page.getByText("Fixture imported. The mock list is up to date.").waitFor();
	await page.getByText("/orders", { exact: true }).waitFor();
	const headers = {};
	if (open) headers["X-DevLab-Environment"] = destination.environment.id;
	else {
		const token = await api("POST", `/api/v1/environments/${destination.environment.id}/tokens`, { name: "synthetic fixture browser", role: "developer", ttl_seconds: 3600 });
		headers.Authorization = "Bearer " + token.secret;
	}
	const listener = `http://127.0.0.1:${open ? 8377 : 8378}`;
	const capture = await page.request.post(listener + "/orders", { headers, data: { test: "synthetic" } });
	check(capture.status() === 202 && await capture.text() === '{"accepted":true}', "Imported mock returned the wrong response.");
	check(capture.headersArray().filter((header) => header.name.toLowerCase() === "x-example").length === 2, "Imported repeated headers were lost.");
	const captures = await api("GET", `/api/v1/environments/${destination.environment.id}/webhooks`);
	check(captures.messages.length === 1, "The destination did not capture the mock request.");
	const conflicting = { version: 1, rules: [{ method: "GET", path: "/new-first", status: 200, content_type: "text/plain", body: "new" }, fixture.rules.find((rule) => rule.path === "/orders")] };
	await page.getByLabel("Fixture file").setInputFiles({ name: "conflict.json", mimeType: "application/json", buffer: Buffer.from(JSON.stringify(conflicting)) });
	await page.getByRole("button", { name: "Import fixture", exact: true }).click();
	await page.getByRole("alert").getByText(/No mocks were imported/).waitFor();
	check((await api("GET", destination.endpoint)).rules.length === 2, "Conflict left partial rules.");
	const invalid = Buffer.concat([Buffer.from('{"version":1,"rules":[{"method":"GET","path":"/bad","status":200,"content_type":"text/plain","body":"'), Buffer.from([255]), Buffer.from('"}]}')]);
	await page.getByLabel("Fixture file").setInputFiles({ name: "invalid.json", mimeType: "application/json", buffer: invalid });
	await page.getByRole("button", { name: "Import fixture", exact: true }).click();
	await page.getByRole("alert").getByText("Invalid fixture. Check the file and try again.").waitFor();
	check((await api("GET", destination.endpoint)).rules.length === 2, "Invalid UTF-8 changed the rules.");
	const retryFixture = { version: 1, rules: [{ method: "GET", path: "/after-retry", status: 200, content_type: "text/plain", body: "recovered" }] };
	await page.getByLabel("Fixture file").setInputFiles({ name: "retry.json", mimeType: "application/json", buffer: Buffer.from(JSON.stringify(retryFixture)) });
	const fixtureURL = origin + destination.endpoint + "/fixture";
	await page.route(fixtureURL, (route) => route.request().method() === "POST" ? route.abort("failed") : route.continue());
	await page.getByRole("button", { name: "Import fixture", exact: true }).click();
	await page.getByRole("alert").getByText("Could not confirm whether the fixture was imported. Refresh the list before trying again.").waitFor();
	await page.unroute(fixtureURL);
	await page.getByRole("button", { name: "Retry", exact: true }).click();
	await page.getByRole("button", { name: "Import fixture", exact: true }).click();
	await page.getByText("Fixture imported. The mock list is up to date.").waitFor();
	check((await api("GET", destination.endpoint)).rules.length === 3, "Import did not recover after a network failure.");
	if (!open) {
		const viewer = await page.context().browser().newContext();
		try {
			const target = await viewer.newPage();
			await login(target, "fixture-viewer", "synthetic-viewer-password");
			await openMocks(target, source);
			check(await target.getByLabel("Fixture file").count() === 0, "Viewer was offered an import action.");
			const [viewerDownload] = await Promise.all([target.waitForEvent("download"), target.getByRole("button", { name: "Export fixture", exact: true }).click()]);
			check(viewerDownload.suggestedFilename() === "devlab-mocks.json", "Viewer export failed.");
			const denied = await target.request.get(origin + privateProject.endpoint + "/fixture");
			check(denied.status() === 404, "Viewer exported another project's fixture.");
		} finally { await viewer.close(); }
	}
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark", reducedMotion: "reduce" });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	await page.getByRole("button", { name: "تصدير ملف المحاكاة", exact: true }).waitFor();
	await page.getByRole("button", { name: "تصدير ملف المحاكاة", exact: true }).scrollIntoViewIfNeeded();
	const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
	check(layout.scroll <= layout.width && layout.dir === "rtl" && layout.theme === "dark", "Fixture controls overflow in Arabic dark mode.");
	check(errors.length === 0, "Fixture workflow raised a browser exception.");
	return { result: "PASS", mode: open ? "open" : "local-account", checks: ["download and import", "capture and repeated headers", "atomic conflict", "invalid UTF-8", "network failure and retry", "viewer access", "Arabic dark mobile"] };
}
