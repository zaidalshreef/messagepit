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
	const group = await api("POST", "/api/v1/groups", { name: "Mock editing fixture" });
	if (!open) await api("POST", `/api/v1/groups/${group.id}/members`, { subject: "mock-viewer" });
	const project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "Synthetic mock editing" });
	if (!open) await api("POST", `/api/v1/projects/${project.id}/members`, { subject: "mock-viewer", role: "viewer" });
	const environment = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
	const endpoint = `/api/v1/environments/${environment.id}/mock-rules`;
	const initial = { method: "POST", path: "/api/original", status: 503, content_type: "text/plain", body: "original" };
	const created = (await api("POST", endpoint, initial)).rule;
	await api("POST", endpoint, { method: "GET", path: "/occupied", status: 200, content_type: "text/plain", body: "occupied" });
	const removed = (await api("POST", endpoint, { method: "GET", path: "/removed", status: 200, content_type: "text/plain", body: "temporary" })).rule;
	const headers = {};
	if (open) headers["X-DevLab-Environment"] = environment.id;
	else {
		const token = await api("POST", `/api/v1/environments/${environment.id}/tokens`, { name: "synthetic browser", role: "developer", ttl_seconds: 3600 });
		headers.Authorization = "Bearer " + token.secret;
	}
	const listener = `http://127.0.0.1:${open ? 8377 : 8378}`;
	const workspace = `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(environment.id)}`;
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.emulateMedia({ colorScheme: "light", reducedMotion: "reduce" });
	await page.goto(origin + workspace);
	await page.getByRole("button", { name: "API mocks", exact: true }).click();
	await page.getByText("/api/original", { exact: true }).waitFor();
	const edit = page.getByRole("button", { name: "Edit mock POST /api/original", exact: true });
	check(await edit.count() === 1, "Existing mocks have no edit action.");
	await edit.click();
	await page.getByRole("heading", { name: "Edit mock response", exact: true }).waitFor();
	check(await page.getByRole("heading", { name: "Edit mock response", exact: true }).evaluate((element) => document.activeElement === element), "The editor did not receive keyboard focus.");
	check(await page.getByRole("button", { name: "Delete mock POST /api/original" }).isDisabled(), "A rule can be deleted while its editor is open.");
	check((await page.getByLabel("Response body").inputValue()) === "original", "Edit form did not load the existing response.");
	await page.getByLabel("Response body").fill("unsaved draft");
	await api("PUT", `${endpoint}/${created.id}`, { rule: { ...initial, status: 202, body: "other edit" }, expected: initial });
	await page.getByRole("button", { name: "Save changes", exact: true }).click();
	await page.getByRole("alert").getByText(/changed since it was opened/).waitFor();
	check((await page.getByLabel("Response body").inputValue()) === "unsaved draft", "A conflict discarded the draft.");
	let response = await page.request.post(listener + "/api/original", { headers });
	check(response.status() === 202 && await response.text() === "other edit", "A stale edit overwrote another change.");
	await page.getByRole("button", { name: "Cancel", exact: true }).click();
	await page.getByRole("button", { name: "Edit mock POST /api/original", exact: true }).click();
	check((await page.getByLabel("Response body").inputValue()) === "other edit", "Cancel did not reload the latest rule.");
	await page.getByLabel("Method", { exact: true }).selectOption("PATCH");
	await page.getByLabel("Request path").fill("/api/changed");
	await page.getByLabel("Response status").fill("201");
	await page.getByLabel("Response body").fill("updated مرحبا");
	await page.getByRole("button", { name: "Save changes", exact: true }).click();
	await page.getByText("Mock updated. Matching requests will use the new response.").waitFor();
	const rules = (await api("GET", endpoint)).rules;
	check(rules.find((rule) => rule.id === created.id)?.created_at === created.created_at, "Editing replaced the rule or changed its creation date.");
	response = await page.request.fetch(listener + "/api/changed", { method: "PATCH", headers });
	check(response.status() === 201 && await response.text() === "updated مرحبا", "Edited response was not served.");
	response = await page.request.post(listener + "/api/original", { headers });
	check(response.status() === 200 && !response.headers()["x-mim-devlab-mock"], "The old match was still active.");
	await page.screenshot({ path: `../http-mock-edit-evidence/${open ? "open" : "local"}-desktop.png` });
	await page.getByRole("button", { name: "Edit mock PATCH /api/changed", exact: true }).click();
	await page.getByLabel("Method", { exact: true }).selectOption("GET");
	await page.getByLabel("Request path").fill("/occupied");
	await page.getByRole("button", { name: "Save changes", exact: true }).click();
	await page.getByRole("alert").getByText(/already uses this method and path/).waitFor();
	await page.getByRole("button", { name: "Cancel", exact: true }).click();
	await page.getByRole("button", { name: "Edit mock GET /removed", exact: true }).click();
	await page.getByLabel("Response body").fill("draft after deletion");
	await api("DELETE", `${endpoint}/${removed.id}`);
	await page.getByRole("button", { name: "Save changes", exact: true }).click();
	await page.getByRole("alert").getByText("This mock is no longer available or your access has changed. Cancel to refresh.").waitFor();
	check((await page.getByLabel("Response body").inputValue()) === "draft after deletion", "A deleted rule discarded the draft.");
	await page.getByRole("button", { name: "Cancel", exact: true }).click();
	await page.getByRole("button", { name: "Edit mock PATCH /api/changed", exact: true }).waitFor();
	check(await page.getByRole("button", { name: "Edit mock GET /removed", exact: true }).count() === 0, "The deleted rule remained after refresh.");
	await page.getByRole("button", { name: "Edit mock PATCH /api/changed", exact: true }).click();
	await page.getByLabel("Response body").fill("network draft");
	const updatePath = origin + `${endpoint}/${created.id}`;
	await page.route(updatePath, (route) => route.abort("failed"));
	await page.getByRole("button", { name: "Save changes", exact: true }).click();
	await page.getByRole("alert").getByText("Could not confirm whether the mock was updated. Cancel to reload its current response.").waitFor();
	check((await page.getByLabel("Response body").inputValue()) === "network draft", "A network failure discarded the draft.");
	await page.unroute(updatePath);
	await page.getByRole("button", { name: "Cancel", exact: true }).click();
	await page.getByRole("button", { name: "Edit mock PATCH /api/changed", exact: true }).waitFor();
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark", reducedMotion: "reduce" });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	await page.getByRole("button", { name: "تعديل محاكاة PATCH /api/changed", exact: true }).click();
	await page.getByRole("heading", { name: "تعديل استجابة المحاكاة", exact: true }).waitFor();
	const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
	check(layout.scroll <= layout.width && layout.dir === "rtl" && layout.theme === "dark", "Edit form overflows in Arabic dark mode.");
	await page.screenshot({ path: `../http-mock-edit-evidence/${open ? "open" : "local"}-mobile.png` });
	if (!open) {
		const viewer = await page.context().browser().newContext();
		try {
			const target = await viewer.newPage();
			await login(target, "mock-viewer", "synthetic-viewer-password");
			await target.goto(origin + workspace);
			await target.getByRole("button", { name: "API mocks", exact: true }).click();
			await target.getByText("Ask a project developer to manage mocks.").waitFor();
			check(await target.getByRole("button", { name: /Edit mock/ }).count() === 0, "Viewer was offered an edit action.");
		} finally { await viewer.close(); }
	}
	check(errors.length === 0, "The mock editing flow raised a browser exception.");
	return { result: "PASS", mode: open ? "open" : "local-account", checks: ["edit and capture", "stale and duplicate conflicts", "deleted rule recovery", "unknown network outcome", "draft recovery", "identity retained", "viewer permissions", "Arabic dark mobile"] };
}
