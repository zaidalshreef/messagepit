/* Run after scoped-webhook-cors.browser.js against the same isolated fixture. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(origin === "http://127.0.0.1:8038", "This test requires the isolated loopback instance on port 8038.");
	const login = async (target, username, password) => {
		await target.goto(origin + "/auth/login");
		await target.getByLabel("Username").fill(username);
		await target.getByLabel("Password").fill(password);
		await target.getByRole("button", { name: "Sign in" }).click();
		await target.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
	};
	await login(page, "admin", "synthetic-webhook-admin-password");
	const call = async (method, path, data) => {
		const response = await page.request.fetch(origin + path, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic setup or read failed (${response.status()}).`);
		const body = await response.text();
		return body ? JSON.parse(body) : null;
	};
	const group = (await call("GET", "/api/v1/groups")).groups.find((item) => item.name === "Webhook test group");
	const project = (await call("GET", `/api/v1/groups/${group.id}/projects`)).projects.find((item) => item.name === "Visible webhooks");
	const environment = (await call("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
	const base = `/api/v1/environments/${environment.id}/webhooks`;
	const item = (await call("GET", base)).messages.find((message) => message.Path === "/browser/visible");
	const expected = await call("GET", `${base}/${item.ID}`);
	const issued = await call("POST", `/api/v1/environments/${environment.id}/tokens`, { name: "Synthetic empty body", role: "developer", ttl_seconds: 3600 });
	const empty = await page.request.get("http://127.0.0.1:1838/browser/empty", { headers: { Authorization: `Bearer ${issued.secret}` } });
	check(empty.status() === 200, "Synthetic empty webhook was not captured.");
	const viewer = await page.context().browser().newContext();
	try {
		const target = await viewer.newPage();
		await login(target, "webhook-viewer", "synthetic-webhook-viewer-password");
		await target.goto(origin + `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(environment.id)}`);
		await target.getByRole("button", { name: "Webhooks", exact: true }).click();
		await target.getByRole("button", { name: /POST \/browser\/visible/ }).click();
		const region = target.locator("#project-capture-detail");
		await region.getByRole("heading", { name: "Request body", exact: true }).waitFor({ timeout: 5000 });
		check((await region.getByText("Content type", { exact: true }).count()) === 1 && (await region.getByText("Body size", { exact: true }).count()) === 1, "Request metadata labels are missing.");
		check((await region.getByText("run=one", { exact: true }).count()) === 1 && (await region.getByText("Query string", { exact: true }).count()) === 1, "Query string is not identified.");
		check((await region.getByRole("heading", { name: "Request headers", exact: true }).count()) === 1 && (await region.getByText("X-Browser-Trace", { exact: true }).count()) === 1 && (await region.getByText("trace-synthetic", { exact: true }).count()) === 1, "Request headers are not clearly presented.");
		const body = region.getByRole("region", { name: "Request body" });
		check((await body.textContent()) === expected.Body && (await region.locator("img").count()) === 0 && !(await target.evaluate(() => window.webhookExecuted === true)), "Request body changed or became executable.");
		await body.focus();
		check(await body.evaluate((element) => document.activeElement === element), "The body cannot receive keyboard focus.");
		await target.getByRole("button", { name: /GET \/browser\/empty/ }).first().click();
		await region.getByText("No request body.", { exact: true }).waitFor();
		check((await region.getByText("run=one", { exact: true }).count()) === 0 && (await region.getByText("trace-synthetic", { exact: true }).count()) === 0, "Previous request details remain visible.");
		await target.setViewportSize({ width: 320, height: 900 });
		await target.emulateMedia({ colorScheme: "dark" });
		await target.getByRole("button", { name: "التبديل إلى العربية" }).click();
		await region.getByText("لا يحتوي الطلب على محتوى.", { exact: true }).waitFor();
		const layout = await target.evaluate(() => ({ width: document.documentElement.clientWidth, scrollWidth: document.documentElement.scrollWidth, direction: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
		check(layout.scrollWidth <= layout.width && layout.direction === "rtl" && layout.theme === "dark", "Mobile Arabic or dark layout failed.");
		check((await region.getByText("نوع المحتوى", { exact: true }).count()) === 1 && (await region.getByRole("heading", { name: "ترويسات الطلب", exact: true }).count()) === 1, "Webhook labels are not localized.");
	} finally {
		await viewer.close();
	}
	return { result: "PASS", checks: ["labeled request details", "query and headers", "unchanged safe body", "keyboard scroll region", "empty body", "record switching", "mobile Arabic dark"] };
}
