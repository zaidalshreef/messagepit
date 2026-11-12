/* Run with playwright-cli against the isolated synthetic local-auth instance. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const app = new URL(page.url());
	check(app.hostname === "127.0.0.1" && app.port === "8038", "This test requires the isolated loopback instance on port 8038.");
	const origin = app.origin;
	await page.goto(origin + "/auth/login");
	await page.getByLabel("Username").fill("admin");
	await page.getByLabel("Password").fill("synthetic-webhook-admin-password");
	await page.getByRole("button", { name: "Sign in" }).click();
	await page.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
	const call = async (method, path, data) => {
		const response = await page.request.fetch(origin + path, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic setup or read failed: ${method} ${path} (${response.status()})`);
		const body = await response.text();
		return body ? JSON.parse(body) : null;
	};
	await call("POST", "/api/v1/local-users", { username: "webhook-viewer", password: "synthetic-webhook-viewer-password" });
	const group = await call("POST", "/api/v1/groups", { name: "Webhook test group" });
	await call("POST", `/api/v1/groups/${group.id}/members`, { subject: "webhook-viewer" });
	const projects = [];
	for (const name of ["Visible webhooks", "Hidden webhooks"]) {
		const project = await call("POST", `/api/v1/groups/${group.id}/projects`, { name });
		if (projects.length === 0) await call("POST", `/api/v1/projects/${project.id}/members`, { subject: "webhook-viewer", role: "viewer" });
		const environment = (await call("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
		const writer = await call("POST", `/api/v1/environments/${environment.id}/tokens`, { name: "Synthetic browser", role: "developer", ttl_seconds: 3600 });
		projects.push({ project, environment, secret: writer.secret });
	}
	const viewerToken = await call("POST", `/api/v1/environments/${projects[0].environment.id}/tokens`, { name: "Synthetic reader", role: "viewer", ttl_seconds: 3600 });
	await page.goto("http://127.0.0.1:8039/");
	const captures = await page.evaluate(async ({ first, second, viewer }) => {
		const send = async (method, path, secret, body) => {
			try {
				const response = await fetch(`http://127.0.0.1:1838${path}`, {
					method, credentials: "omit", headers: { Authorization: `Bearer ${secret}`, "Content-Type": "application/json", "X-Browser-Trace": "trace-synthetic" }, body,
				});
				return response.status;
			} catch { return 0; }
		};
		const dangerous = JSON.stringify({ message: "<img src=x onerror=window.webhookExecuted=true>", marker: "visible-browser-payload" });
		return {
			post: await send("POST", "/browser/visible?run=one", first, dangerous),
			options: await send("OPTIONS", "/browser/options?run=two", first, '{"marker":"options-body"}'),
			other: await send("POST", "/browser/hidden", second, '{"marker":"hidden-browser-payload"}'),
			viewer: await send("POST", "/browser/denied-viewer", viewer, "{}"),
			invalid: await send("POST", "/browser/denied-invalid", "invalid", "{}"),
		};
	}, { first: projects[0].secret, second: projects[1].secret, viewer: viewerToken.secret });
	check(captures.post === 200, `Authorized cross-origin webhook failed (${captures.post}).`);
	check(captures.options === 200 && captures.other === 200 && captures.viewer === 401 && captures.invalid === 401, `Browser capture or credential denial failed: ${JSON.stringify(captures)}`);
	const base = (entry) => `/api/v1/environments/${entry.environment.id}/webhooks`;
	const firstList = await call("GET", base(projects[0]));
	const secondList = await call("GET", base(projects[1]));
	check(firstList.messages.length === 2 && secondList.messages.length === 1, "Preflights, denied requests or cross-project captures were stored.");
	const option = firstList.messages.find((item) => item.Method === "OPTIONS");
	const post = firstList.messages.find((item) => item.Method === "POST");
	check(option && post && secondList.messages[0].Path === "/browser/hidden", "Captured methods or project ownership are wrong.");
	const detail = await call("GET", `${base(projects[0])}/${option.ID}`);
	check(detail.Query === "run=two" && detail.Body.includes("options-body") && !Object.keys(detail.Headers).some((name) => name.toLowerCase() === "authorization"), "OPTIONS content or credential redaction failed.");
	const search = await call("GET", `${base(projects[0])}?query=visible-browser-payload`);
	check(search.total === 1 && search.messages[0].ID === post.ID, "Scoped body search failed.");
	const viewerContext = await page.context().browser().newContext();
	try {
		const viewerPage = await viewerContext.newPage();
		await viewerPage.goto(origin + "/auth/login");
		await viewerPage.getByLabel("Username").fill("webhook-viewer");
		await viewerPage.getByLabel("Password").fill("synthetic-webhook-viewer-password");
		await viewerPage.getByRole("button", { name: "Sign in" }).click();
		await viewerPage.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
		check((await viewerPage.request.get(origin + base(projects[1]))).status() === 404, "Viewer accessed a different project's webhooks.");
		await viewerPage.goto(origin + `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(projects[0].project.id)}&environment=${encodeURIComponent(projects[0].environment.id)}`);
		await viewerPage.getByRole("button", { name: "Webhooks", exact: true }).click();
		await viewerPage.getByRole("button", { name: /POST \/browser\/visible/ }).click();
		const region = viewerPage.locator("#project-capture-detail");
		await region.getByText(/visible-browser-payload/).waitFor();
		check((await region.locator("img").count()) === 0 && !(await viewerPage.evaluate(() => window.webhookExecuted === true)), "Webhook body became executable markup.");
		check((await viewerPage.getByText("hidden-browser-payload").count()) === 0, "Another project's webhook appeared in the inbox.");
	} finally {
		await viewerContext.close();
	}
	return { result: "PASS", checks: ["cross-origin bearer capture", "OPTIONS capture", "preflight not stored", "writer and viewer roles", "project isolation", "body search", "safe inspection"] };
}
