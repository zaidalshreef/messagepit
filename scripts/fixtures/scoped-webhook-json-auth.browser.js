/* Run only against a fresh synthetic local-account runtime on 8055/1855. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(origin === "http://127.0.0.1:8055", "This test requires the isolated runtime on port 8055.");
	const login = async (target, username, password) => {
		await target.goto(origin + "/auth/login");
		await target.getByLabel("Username").fill(username);
		await target.getByLabel("Password").fill(password);
		await target.getByRole("button", { name: "Sign in" }).click();
		await target.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
	};
	await login(page, "admin", "synthetic-json-admin-password");
	const call = async (method, path, data) => {
		const response = await page.request.fetch(origin + path, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic setup failed (${response.status()}).`);
		const body = await response.text();
		return body ? JSON.parse(body) : null;
	};
	await call("POST", "/api/v1/local-users", { username: "json-viewer", password: "synthetic-json-viewer-password" });
	const group = await call("POST", "/api/v1/groups", { name: "Synthetic JSON checks" });
	await call("POST", `/api/v1/groups/${group.id}/members`, { subject: "json-viewer" });
	const projects = [];
	for (const name of ["Visible webhooks", "Hidden webhooks"]) {
		const project = await call("POST", `/api/v1/groups/${group.id}/projects`, { name });
		if (!projects.length) await call("POST", `/api/v1/projects/${project.id}/members`, { subject: "json-viewer", role: "viewer" });
		const environment = (await call("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
		const token = await call("POST", `/api/v1/environments/${environment.id}/tokens`, { name: "Synthetic writer", role: "developer", ttl_seconds: 3600 });
		const capture = await page.request.post(`http://127.0.0.1:1855/${projects.length ? "hidden" : "visible"}`, { headers: { Authorization: `Bearer ${token.secret}` }, data: { event: { status: projects.length ? "hidden" : "visible" }, private: "synthetic-secret" } });
		check(capture.status() === 200, "Synthetic webhook capture failed.");
		const record = (await call("GET", `/api/v1/environments/${environment.id}/webhooks`)).messages[0];
		projects.push({ project, environment, token, record });
	}
	const viewer = await page.context().browser().newContext();
	try {
		const target = await viewer.newPage();
		await login(target, "json-viewer", "synthetic-json-viewer-password");
		const base = (entry) => `/api/v1/environments/${entry.environment.id}/webhooks/${entry.record.ID}/assert-json`;
		const assertion = { pointer: "/event/status", expected_json: '"visible"' };
		const request = (path) => target.request.post(origin + path, { data: assertion, headers: { Origin: origin } });
		const allowed = await request(base(projects[0]));
		check(allowed.status() === 200 && (await allowed.json()).matched === true, "Viewer could not check the authorized webhook.");
		const denied = await request(base(projects[1]));
		check(denied.status() === 404 && !(await denied.text()).includes("synthetic-secret"), "Viewer checked another project's webhook.");
		const mismatch = await request(`/api/v1/environments/${projects[0].environment.id}/webhooks/${projects[1].record.ID}/assert-json`);
		check(mismatch.status() === 404, "A record from another environment was accepted.");
		await target.goto(origin + `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(projects[0].project.id)}&environment=${encodeURIComponent(projects[0].environment.id)}`);
		await target.getByRole("button", { name: "Webhooks", exact: true }).click();
		await target.getByRole("button", { name: /POST \/visible/ }).click();
		const detail = target.locator("#project-capture-detail");
		await detail.getByText("Check a JSON value", { exact: true }).click();
		await detail.getByLabel("JSON pointer").fill("/event/status");
		await detail.getByLabel("Expected JSON value").fill('"visible"');
		await detail.getByRole("button", { name: "Check value" }).click();
		await detail.getByText("Value matches.").waitFor();
		await call("DELETE", `/api/v1/projects/${projects[0].project.id}/members`, { subject: "json-viewer" });
		await detail.getByLabel("Expected JSON value").fill('"other"');
		await detail.getByRole("button", { name: "Check value" }).click();
		await detail.getByText("Unable to check this webhook. It may no longer be available.").waitFor();
		check((await request(base(projects[0]))).status() === 404, "Removed project grant remained usable.");
		await call("DELETE", `/api/v1/environments/${projects[0].environment.id}/tokens/${projects[0].token.token.id}`);
		const revoked = await page.request.post(origin + base(projects[0]), { data: assertion, headers: { Authorization: `Bearer ${projects[0].token.secret}`, Origin: origin } });
		check(revoked.status() === 401, "Revoked service token remained usable.");
	} finally {
		await viewer.close();
	}
	return { result: "PASS", checks: ["local-account viewer", "scoped JSON check", "cross-project denial", "grant removal", "token revocation"] };
}
