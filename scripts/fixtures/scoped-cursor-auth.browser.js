/* Run only against the disposable local-account workspace on ports 18052–18352. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(origin === "http://127.0.0.1:18052", "Use only the disposable cursor account workspace.");
	const viewerName = `cursor-viewer-${Date.now()}`;
	const login = async (target, username, password) => {
		await target.goto(origin + "/auth/login");
		await target.getByLabel("Username").fill(username);
		await target.getByLabel("Password").fill(password);
		await target.getByRole("button", { name: "Sign in" }).click();
		await target.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
	};
	await login(page, "admin", "synthetic-cursor-admin-password");
	const api = async (method, path, data) => {
		const response = await page.request.fetch(origin + path, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic setup returned ${response.status()}.`);
		const text = await response.text();
		return text ? JSON.parse(text) : null;
	};
	await api("POST", "/api/v1/local-users", { username: viewerName, password: "synthetic-cursor-viewer-password" });
	const group = await api("POST", "/api/v1/groups", { name: `Cursor account fixture ${Date.now()}` });
	await api("POST", `/api/v1/groups/${group.id}/members`, { subject: viewerName });
	const entries = [];
	for (const name of ["Visible cursor project", "Hidden cursor project"]) {
		const project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name });
		const environment = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
		const token = await api("POST", `/api/v1/environments/${environment.id}/tokens`, { name: "Synthetic writer", role: "developer", ttl_seconds: 3600 });
		entries.push({ project, environment, secret: token.secret });
	}
	await api("POST", `/api/v1/projects/${entries[0].project.id}/members`, { subject: viewerName, role: "viewer" });
	const send = async (kind, number, entry) => {
		const marker = `cursor-auth-${kind}-${number}`;
		let response;
		if (kind === "email") {
			response = await page.request.post("http://127.0.0.1:18152/v3/mail/send", { headers: { Authorization: `Bearer ${entry.secret}` }, data: { from: { email: "sender@example.test" }, subject: marker, personalizations: [{ to: [{ email: "recipient@example.test" }] }], content: [{ type: "text/plain", value: marker }] } });
			check(response.status() === 202, "Synthetic authenticated email failed.");
		} else if (kind === "sms") {
			response = await page.request.post("http://127.0.0.1:18252/2010-04-01/Accounts/ACsynthetic/Messages.json", { headers: { Authorization: `Basic ${Buffer.from(`ACsynthetic:${entry.secret}`).toString("base64")}` }, form: { From: "+15550001111", To: "+15552223333", Body: marker } });
			check(response.status() === 201, "Synthetic authenticated SMS failed.");
		} else {
			response = await page.request.post(`http://127.0.0.1:18352/${marker}`, { headers: { Authorization: `Bearer ${entry.secret}` }, data: marker });
			check(response.ok(), "Synthetic authenticated webhook failed.");
		}
	};
	for (let number = 0; number < 7; number++) await Promise.all(["email", "sms", "webhook"].map((kind) => send(kind, number, entries[0])));
	await Promise.all(["email", "sms", "webhook"].map((kind) => send(kind, 999, entries[1])));
	const viewer = await page.context().browser().newContext({ viewport: { width: 390, height: 844 } });
	const service = await page.context().browser().newContext();
	try {
		const target = await viewer.newPage();
		await login(target, viewerName, "synthetic-cursor-viewer-password");
		const visible = entries[0].environment.id, hidden = entries[1].environment.id;
		const cursors = {};
		for (const [path, kind] of [["messages", "email"], ["sms", "sms"], ["webhooks", "webhook"]]) {
			const base = `/api/v1/environments/${visible}/${path}`;
			let cursor = "";
			const seen = new Set();
			for (let index = 0; index < 4; index++) {
				const response = await target.request.get(origin + base, { params: { cursor, limit: 2, query: "cursor-auth" } });
				check(response.status() === 200, `${kind} viewer cursor request failed.`);
				const result = await response.json();
				for (const item of result.messages) { check(!seen.has(item.ID), `${kind} repeated a capture.`); seen.add(item.ID); }
				if (index === 0) {
					cursors[path] = result.next_cursor;
					const denied = await target.request.get(origin + `/api/v1/environments/${hidden}/${path}`, { params: { cursor: result.next_cursor, limit: 2, query: "cursor-auth" } });
					check(denied.status() === 404, `${kind} exposed another project.`);
					const mismatched = await page.request.get(origin + `/api/v1/environments/${hidden}/${path}`, { params: { cursor: result.next_cursor, limit: 2, query: "cursor-auth" } });
					check(mismatched.status() === 400, `${kind} cursor could be reused in another environment.`);
					const tokenResult = await service.request.get(origin + base, { headers: { Authorization: `Bearer ${entries[0].secret}` }, params: { cursor: result.next_cursor, limit: 2, query: "cursor-auth" } });
					check(tokenResult.status() === 200, `${kind} service credential could not read its environment.`);
					const tokenDenied = await service.request.get(origin + `/api/v1/environments/${hidden}/${path}`, { headers: { Authorization: `Bearer ${entries[0].secret}` }, params: { cursor: result.next_cursor, limit: 2, query: "cursor-auth" } });
					check(tokenDenied.status() === 404, `${kind} service credential crossed environments.`);
				}
				cursor = result.next_cursor;
				if (!cursor) break;
			}
			check(seen.size === 7 && !cursor, `${kind} did not return every authorized capture.`);
		}
		await target.goto(origin + `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(entries[0].project.id)}&environment=${encodeURIComponent(visible)}`);
		await target.getByRole("button", { name: /cursor-auth-email-/ }).first().waitFor();
		check(await target.getByText("cursor-auth-email-999").count() === 0, "The inbox showed another project's email.");
		await api("DELETE", `/api/v1/projects/${entries[0].project.id}/members`, { subject: viewerName });
		for (const path of ["messages", "sms", "webhooks"]) {
			const result = await target.request.get(origin + `/api/v1/environments/${visible}/${path}`, { params: { cursor: cursors[path], limit: 2, query: "cursor-auth" } });
			check(result.status() === 404, `${path} remained accessible after role revocation.`);
		}
	} finally { await service.close(); await viewer.close(); }
	return { result: "PASS", checks: ["local sign-in", "viewer cursor pages", "cross-project and cross-cursor denial", "scoped service credential", "revoked project role", "mobile inbox"] };
}
