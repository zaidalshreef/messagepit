/* Run only against disposable workspaces on 8077/8377 (open) or 8078/8378 (local). */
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
	if (!open) await api("POST", "/api/v1/local-users", { username: "mock-viewer", password: "synthetic-viewer-password" });
	const group = await api("POST", "/api/v1/groups", { name: "Mock headers fixture" });
	if (!open) await api("POST", `/api/v1/groups/${group.id}/members`, { subject: "mock-viewer" });
	const project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "Synthetic mock headers" });
	if (!open) await api("POST", `/api/v1/projects/${project.id}/members`, { subject: "mock-viewer", role: "viewer" });
	const environment = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
	const endpoint = `/api/v1/environments/${environment.id}/mock-rules`;
	const requestHeaders = {};
	if (open) requestHeaders["X-DevLab-Environment"] = environment.id;
	else {
		const token = await api("POST", `/api/v1/environments/${environment.id}/tokens`, { name: "synthetic browser", role: "developer", ttl_seconds: 3600 });
		requestHeaders.Authorization = "Bearer " + token.secret;
	}
	const listener = `http://127.0.0.1:${open ? 8377 : 8378}`;
	const workspace = `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(environment.id)}`;
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.emulateMedia({ colorScheme: "light", reducedMotion: "reduce" });
	await page.goto(origin + workspace);
	await page.getByRole("button", { name: "API mocks", exact: true }).click();
	await page.getByRole("button", { name: "Create mock", exact: true }).click();
	await page.getByLabel("Request path").fill("/api/headers");
	await page.getByLabel("Response status").fill("429");
	await page.getByLabel("Content type").fill("text/plain");
	await page.getByLabel("Response body").fill("wait");
	for (const [index, name, value] of [[1, "Retry-After", "30"], [2, "X-Trace", "first"], [3, "X-Trace", "second"]]) {
		await page.getByRole("button", { name: "Add header", exact: true }).click();
		await page.getByLabel(`Header name ${index}`, { exact: true }).fill(name);
		await page.getByLabel(`Header value ${index}`, { exact: true }).fill(value);
	}
	await page.screenshot({ path: `../http-mock-headers-evidence/${open ? "open" : "local"}-desktop.png`, fullPage: true });
	await page.getByRole("button", { name: "Save mock", exact: true }).click();
	await page.getByText("Mock created. Requests matching its method and path will receive this response.").waitFor();
	const row = page.locator("article").filter({ hasText: "/api/headers" });
	await row.getByText("View response").click();
	await row.getByText("Retry-After", { exact: true }).waitFor();
	const invoke = () => page.request.get(listener + "/api/headers", { headers: requestHeaders, maxRedirects: 0 });
	let response = await invoke();
	check(response.status() === 429 && await response.text() === "wait" && response.headers()["retry-after"] === "30", "Created mock headers were not served.");
	check((await response.headersArray()).filter((header) => header.name.toLowerCase() === "x-trace").map((header) => header.value).join(",") === "first,second", "Repeated response headers were not preserved.");
	if (open) {
		// A separate local application origin does not inherit the DevLab UI's restrictive CSP.
		const client = await page.context().newPage();
		try {
			await client.goto("http://127.0.0.1:8177/synthetic-client");
			const cors = await client.evaluate(async ({ url, environmentID }) => {
				const result = await fetch(url, { headers: { "X-DevLab-Environment": environmentID } });
				return { status: result.status, retry: result.headers.get("Retry-After"), marker: result.headers.get("X-MIM-DevLab-Mock") };
			}, { url: listener + "/api/headers", environmentID: environment.id });
			check(cors.status === 429 && cors.retry === "30" && cors.marker === "matched", "Browser CORS did not expose mock headers.");
		} finally { await client.close(); }
	}
	await page.getByRole("button", { name: "Edit mock GET /api/headers", exact: true }).click();
	await page.getByLabel("Header value 1", { exact: true }).fill("60");
	await page.getByRole("button", { name: "Remove header 2", exact: true }).click();
	await page.getByRole("button", { name: "Add header", exact: true }).click();
	await page.getByLabel("Header name 3", { exact: true }).fill("X-Changed");
	await page.getByLabel("Header value 3", { exact: true }).fill("<synthetic>");
	await page.getByRole("button", { name: "Save changes", exact: true }).click();
	await page.getByText("Mock updated. Matching requests will use the new response.").waitFor();
	response = await invoke();
	check(response.status() === 429 && response.headers()["retry-after"] === "60" && response.headers()["x-trace"] === "second" && response.headers()["x-changed"] === "<synthetic>", "Editing headers changed the wrong values.");
	const current = (await api("GET", endpoint)).rules.find((rule) => rule.path === "/api/headers");
	const fields = (rule) => ({ method: rule.method, path: rule.path, status: rule.status, content_type: rule.content_type, body: rule.body, headers: rule.headers });
	await page.getByRole("button", { name: "Edit mock GET /api/headers", exact: true }).click();
	await page.getByLabel("Header value 1", { exact: true }).fill("999");
	const changed = fields(current);
	changed.headers = changed.headers.map((header, index) => index === 0 ? { ...header, value: "90" } : header);
	await api("PUT", `${endpoint}/${current.id}`, { rule: changed, expected: fields(current) });
	await page.getByRole("button", { name: "Save changes", exact: true }).click();
	await page.getByRole("alert").getByText(/changed since it was opened/).waitFor();
	check(await page.getByLabel("Header value 1", { exact: true }).inputValue() === "999", "Conflict discarded the header draft.");
	response = await invoke();
	check(response.headers()["retry-after"] === "90", "A stale header edit overwrote another change.");
	await page.getByRole("button", { name: "Cancel", exact: true }).click();
	await page.getByRole("button", { name: "Edit mock GET /api/headers", exact: true }).click();
	await page.getByLabel("Header name 1", { exact: true }).fill("Set-Cookie");
	await page.getByRole("button", { name: "Save changes", exact: true }).click();
	await page.getByRole("alert").getByText(/Check the method, path, response status, content type and headers/).waitFor();
	response = await invoke();
	check(response.headers()["retry-after"] === "90" && !response.headers()["set-cookie"], "A reserved header changed the stored rule.");
	await page.getByRole("button", { name: "Cancel", exact: true }).click();
	await page.getByRole("button", { name: "Edit mock GET /api/headers", exact: true }).waitFor();
	if (!open) {
		const viewer = await page.context().browser().newContext();
		try {
			const target = await viewer.newPage();
			await login(target, "mock-viewer", "synthetic-viewer-password");
			await target.goto(origin + workspace);
			await target.getByRole("button", { name: "API mocks", exact: true }).click();
			await target.getByText("Ask a project developer to manage mocks.").waitFor();
			await target.getByText("View response").click();
			await target.getByText("Retry-After", { exact: true }).waitFor();
			check(await target.getByRole("button", { name: /Edit mock|Create mock/ }).count() === 0, "Viewer was offered write actions.");
		} finally { await viewer.close(); }
	}
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark", reducedMotion: "reduce" });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	await page.getByRole("button", { name: "تعديل محاكاة GET /api/headers", exact: true }).click();
	await page.getByLabel("اسم الترويسة 1", { exact: true }).waitFor();
	const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
	check(layout.scroll <= layout.width && layout.dir === "rtl" && layout.theme === "dark", "Header editor overflows in Arabic dark mode.");
	await page.screenshot({ path: `../http-mock-headers-evidence/${open ? "open" : "local"}-mobile.png`, fullPage: true });
	await page.locator('fieldset[aria-describedby="mock-headers-help"]').screenshot({ path: `../http-mock-headers-evidence/${open ? "open" : "local"}-mobile-headers.png` });
	check(errors.length === 0, "The mock header flow raised a browser exception.");
	return { result: "PASS", mode: open ? "open" : "local-account", checks: ["create and serve headers", "repeated fields", "browser CORS", "edit and remove", "conflicts", "reserved headers", "viewer permissions", "Arabic dark mobile"] };
}
