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
	if (!open) {
		await page.goto(origin + "/auth/login");
		const english = page.getByRole("button", { name: "Switch to English" });
		if (await english.isVisible()) await english.click();
		await page.getByLabel("Username").fill("admin");
		await page.getByLabel("Password").fill("synthetic-mock-admin-password");
		await page.getByRole("button", { name: "Sign in", exact: true }).click();
		await page.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
	}
	const api = async (method, path, data) => {
		const response = await page.request.fetch(origin + path, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic setup failed (${response.status()}).`);
		return response.json();
	};
	const group = await api("POST", "/api/v1/groups", { name: `Mock browser ${Date.now()}` });
	const project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "Synthetic API mock" });
	const environment = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
	const headers = {};
	if (open) headers["X-DevLab-Environment"] = environment.id;
	else {
		const token = await api("POST", `/api/v1/environments/${environment.id}/tokens`, { name: "synthetic browser", role: "developer", ttl_seconds: 3600 });
		headers.Authorization = "Bearer " + token.secret;
	}
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.emulateMedia({ colorScheme: "light" });
	await page.goto(origin + `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(environment.id)}`);
	const english = page.getByRole("button", { name: "Switch to English" });
	if (await english.isVisible()) await english.click();
	await page.getByRole("button", { name: "API mocks", exact: true }).click();
	await page.getByRole("heading", { name: "No API mocks yet" }).waitFor();
	await page.getByRole("button", { name: "Create mock", exact: true }).click();
	await page.getByLabel("Method", { exact: true }).selectOption("POST");
	await page.getByLabel("Request path").fill("/api/check");
	await page.getByLabel("Response status").fill("503");
	await page.getByLabel("Content type", { exact: true }).fill("application/json");
	await page.getByLabel("Response body").fill('{"error":"synthetic outage"}');
	await page.getByRole("button", { name: "Save mock" }).click();
	await page.getByText("Mock created. Requests matching its method and path will receive this response.").waitFor();
	await page.getByText("View response", { exact: true }).click();
	await page.getByText('{"error":"synthetic outage"}', { exact: true }).waitFor();
	await page.screenshot({ path: `../http-mock-edit-evidence/legacy-${open ? "open" : "local"}-desktop.png` });
	await page.getByRole("button", { name: "Create mock", exact: true }).click();
	await page.getByLabel("Method", { exact: true }).selectOption("POST");
	await page.getByLabel("Request path").fill("/api/check");
	await page.getByLabel("Response status").fill("503");
	await page.getByRole("button", { name: "Save mock" }).click();
	await page.getByRole("alert").getByText(/already uses this method and path/).waitFor();
	await page.getByRole("button", { name: "Cancel", exact: true }).click();
	const listener = `http://127.0.0.1:${open ? 8377 : 8378}`;
	const matched = await page.request.post(listener + "/api/check?synthetic=1", { headers, data: { source: "browser test" } });
	check(matched.status() === 503 && matched.headers()["x-mim-devlab-mock"] === "matched" && (await matched.json()).error === "synthetic outage", "Mock response did not match the configured response.");
	const unmatched = await page.request.get(listener + "/api/check", { headers });
	check(unmatched.status() === 200 && !unmatched.headers()["x-mim-devlab-mock"], "An unmatched method received the mock response.");
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark" });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	await page.getByRole("heading", { name: "محاكاة واجهات البرمجة", exact: true }).waitFor();
	check((await page.getByRole("button", { name: "حذف محاكاة POST /api/check" }).innerText()).trim() === "حذف", "The delete action was not translated.");
	let layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
	check(layout.scroll <= layout.width && layout.dir === "rtl" && layout.theme === "dark", "API mocks overflow in Arabic dark mode.");
	await page.getByRole("heading", { name: "محاكاة واجهات البرمجة", exact: true }).evaluate((node) => node.scrollIntoView({ block: "start" }));
	await page.screenshot({ path: `../http-mock-edit-evidence/legacy-${open ? "open" : "local"}-mobile.png` });
	await page.getByRole("button", { name: "إنشاء محاكاة", exact: true }).click();
	layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth }));
	check(layout.scroll <= layout.width, "The mock form overflows on mobile.");
	await page.screenshot({ path: `../http-mock-edit-evidence/legacy-${open ? "open" : "local"}-form-mobile.png` });
	await page.getByRole("button", { name: "Switch to English" }).click();
	await page.getByRole("button", { name: "Cancel", exact: true }).click();
	await page.getByRole("button", { name: "Captured data", exact: true }).click();
	await page.getByRole("button", { name: "Webhooks", exact: true }).click();
	await page.locator("#project-capture-list button").filter({ hasText: "POST /api/check" }).click();
	await page.locator("#project-capture-detail").getByText(/browser test/).waitFor();
	await page.getByRole("button", { name: "API mocks", exact: true }).click();
	await page.getByRole("button", { name: "Delete mock POST /api/check" }).click();
	await page.getByText("Mock deleted. Matching requests now receive the default response.").waitFor();
	const deleted = await page.request.post(listener + "/api/check", { headers, data: { source: "after deletion" } });
	check(deleted.status() === 200 && !deleted.headers()["x-mim-devlab-mock"], "Deleted rule continued matching.");
	check(errors.length === 0, "The mock workflow raised a browser exception.");
	return { result: "PASS", mode: open ? "open" : "local-account", checks: ["create and inspect", "duplicate conflict", "match and unmatched", "shared capture", "delete", "Arabic dark mobile"] };
}
