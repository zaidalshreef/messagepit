/* Run only against the isolated synthetic local-account instance on 8045/18145. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(origin === "http://127.0.0.1:8045", "This test requires the isolated instance on port 8045.");
	const login = async (target, user, password) => {
		await target.goto(origin + "/auth/login");
		await target.getByLabel("Username").fill(user);
		await target.getByLabel("Password").fill(password);
		await target.getByRole("button", { name: "Sign in" }).click();
		await target.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
	};
	await login(page, "admin", "synthetic-links-admin-password");
	const call = async (method, path, data) => {
		const response = await page.request.fetch(origin + path, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic setup failed (${response.status()}).`);
		const text = await response.text();
		return text ? JSON.parse(text) : null;
	};
	await call("POST", "/api/v1/local-users", { username: "links-viewer", password: "synthetic-links-viewer-password" });
	const group = await call("POST", "/api/v1/groups", { name: "Synthetic email links" });
	await call("POST", `/api/v1/groups/${group.id}/members`, { subject: "links-viewer" });
	const projects = [];
	for (const name of ["Visible addresses", "Hidden addresses"]) {
		const project = await call("POST", `/api/v1/groups/${group.id}/projects`, { name });
		if (!projects.length) await call("POST", `/api/v1/projects/${project.id}/members`, { subject: "links-viewer", role: "viewer" });
		const environment = (await call("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
		const writer = await call("POST", `/api/v1/environments/${environment.id}/tokens`, { name: "Synthetic email writer", role: "developer", ttl_seconds: 3600 });
		projects.push({ project, environment, secret: writer.secret });
	}
	for (const [index, entry] of projects.entries()) {
		const response = await page.request.post("http://127.0.0.1:18145/v3/mail/send", {
			headers: { Authorization: `Bearer ${entry.secret}` },
			data: { personalizations: [{ to: [{ email: "recipient@example.test" }] }], from: { email: "sender@example.test" }, subject: index ? "Hidden synthetic email" : "Visible synthetic email", content: [{ type: "text/plain", value: index ? "https://hidden.example.test/private" : "https://visible.example.test/verify" }] },
		});
		check(response.status() === 202, `Synthetic email capture failed (${response.status()}).`);
		entry.record = (await call("GET", `/api/v1/environments/${entry.environment.id}/messages`)).messages[0];
	}
	const viewer = await page.context().browser().newContext();
	try {
		const target = await viewer.newPage();
		await login(target, "links-viewer", "synthetic-links-viewer-password");
		const base = (entry) => `/api/v1/environments/${entry.environment.id}/messages/${entry.record.ID}/links`;
		const allowed = await target.request.get(origin + base(projects[0]));
		check(allowed.status() === 200 && (await allowed.json()).links.includes("https://visible.example.test/verify"), "Viewer could not read the authorized address.");
		const denied = await target.request.get(origin + base(projects[1]));
		check(denied.status() === 404 && !(await denied.text()).includes("hidden.example.test"), "Viewer accessed another project's address.");
		const mismatched = await target.request.get(origin + `/api/v1/environments/${projects[0].environment.id}/messages/${projects[1].record.ID}/links`);
		check(mismatched.status() === 404, "A record from another environment was accepted.");
		await target.goto(origin + `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(projects[0].project.id)}&environment=${encodeURIComponent(projects[0].environment.id)}`);
		await target.getByRole("button", { name: /Visible synthetic email/ }).click();
		const detail = target.locator("#project-capture-detail");
		await detail.getByRole("heading", { name: "Visible synthetic email" }).waitFor();
		await detail.getByRole("button", { name: "View addresses" }).click();
		await detail.getByRole("region", { name: "Web addresses" }).getByText("https://visible.example.test/verify", { exact: true }).waitFor();
		check((await target.getByText("https://hidden.example.test/private").count()) === 0, "Another project's address appeared in the UI.");
	} finally {
		await viewer.close();
	}
	return { result: "PASS", checks: ["local-account sign-in", "scoped SendGrid capture", "authorized address UI", "cross-project denial", "record ownership"] };
}
