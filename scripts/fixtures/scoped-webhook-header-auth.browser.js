/* Run only against a fresh synthetic local-account runtime on 8055/1855. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(origin === "http://127.0.0.1:8055", "Use only the disposable local-account workspace.");
	const login = async (target, username, password) => {
		await target.goto(origin + "/auth/login");
		await target.getByLabel("Username").fill(username);
		await target.getByLabel("Password").fill(password);
		await target.getByRole("button", { name: "Sign in" }).click();
		await target.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
	};
	await login(page, "admin", "synthetic-header-admin-password");
	const call = async (method, path, data) => {
		const response = await page.request.fetch(origin + path, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic setup failed (${response.status()}).`);
		const body = await response.text();
		return body ? JSON.parse(body) : null;
	};
	const viewerName = `header-viewer-${Date.now()}`;
	await call("POST", "/api/v1/local-users", { username: viewerName, password: "synthetic-header-viewer-password" });
	const group = await call("POST", "/api/v1/groups", { name: `Synthetic header checks ${Date.now()}` });
	await call("POST", `/api/v1/groups/${group.id}/members`, { subject: viewerName });
	const projects = [];
	for (const name of ["Visible webhooks", "Hidden webhooks"]) {
		const project = await call("POST", `/api/v1/groups/${group.id}/projects`, { name });
		if (!projects.length) await call("POST", `/api/v1/projects/${project.id}/members`, { subject: viewerName, role: "viewer" });
		const environment = (await call("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
		const token = await call("POST", `/api/v1/environments/${environment.id}/tokens`, { name: "Synthetic writer", role: "developer", ttl_seconds: 3600 });
		const capture = await page.request.post(`http://127.0.0.1:1855/${projects.length ? "hidden" : "visible"}`, { headers: { Authorization: `Bearer ${token.secret}`, "X-Trace": projects.length ? "hidden" : "visible" }, data: "Synthetic body" });
		check(capture.status() === 200, "Synthetic webhook capture failed.");
		const record = (await call("GET", `/api/v1/environments/${environment.id}/webhooks`)).messages[0];
		projects.push({ project, environment, token, record });
	}
	const viewer = await page.context().browser().newContext();
	try {
		const target = await viewer.newPage();
		await login(target, viewerName, "synthetic-header-viewer-password");
		const base = (entry) => `/api/v1/environments/${entry.environment.id}/webhooks/${entry.record.ID}/assert-header`;
		const assertion = { name: "X-Trace", value: "visible" };
		const request = (path) => target.request.post(origin + path, { data: assertion, headers: { Origin: origin } });
		const allowed = await request(base(projects[0]));
		check(allowed.status() === 200 && (await allowed.json()).matched === true, "Viewer could not check the authorized webhook.");
		check((await request(base(projects[1]))).status() === 404, "Viewer checked another project's webhook.");
		check((await request(`/api/v1/environments/${projects[0].environment.id}/webhooks/${projects[1].record.ID}/assert-header`)).status() === 404, "A record from another environment was accepted.");
		const restricted = await target.request.post(origin + base(projects[0]), { data: { name: "authorization" }, headers: { Origin: origin } });
		check(restricted.status() === 400 && !(await restricted.text()).includes(projects[0].token.secret), "A credential header was exposed.");
		await target.goto(origin + `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(projects[0].project.id)}&environment=${encodeURIComponent(projects[0].environment.id)}`);
		await target.getByRole("button", { name: "Webhooks", exact: true }).click();
		await target.getByRole("button", { name: /POST \/visible/ }).click();
		const detail = target.locator("#project-capture-detail");
		await detail.getByText("Check a header", { exact: true }).click();
		await detail.getByLabel("Header name").fill("X-Trace");
		await detail.getByLabel("Compare an exact value").check();
		await detail.getByLabel("Expected header value").fill("visible");
		await detail.getByRole("button", { name: "Check header" }).click();
		await detail.getByText("Header matches.").waitFor();
		await call("DELETE", `/api/v1/projects/${projects[0].project.id}/members`, { subject: viewerName });
		await detail.getByLabel("Expected header value").fill("other");
		await detail.getByRole("button", { name: "Check header" }).click();
		await detail.getByText("Unable to check this webhook. It may no longer be available.").waitFor();
		check((await request(base(projects[0]))).status() === 404, "Removed project grant remained usable.");
		await call("DELETE", `/api/v1/environments/${projects[0].environment.id}/tokens/${projects[0].token.token.id}`);
		const revoked = await page.request.post(origin + base(projects[0]), { data: assertion, headers: { Authorization: `Bearer ${projects[0].token.secret}`, Origin: origin } });
		check(revoked.status() === 401, "Revoked service token remained usable.");
	} finally {
		await viewer.close();
	}
	return { result: "PASS", checks: ["local-account viewer", "cross-project and credential-header denial", "grant removal", "token revocation"] };
}
