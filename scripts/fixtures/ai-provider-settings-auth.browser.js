/* Run only against the disposable local-account workspace on 127.0.0.1:18050. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(origin === "http://127.0.0.1:18050", "Use only the disposable local-account workspace.");
	const login = async (target, username, password) => {
		await target.goto(origin + "/auth/login");
		await target.getByLabel("Username").fill(username);
		await target.getByLabel("Password").fill(password);
		await target.getByRole("button", { name: "Sign in" }).click();
		await target.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
	};
	await login(page, "admin", "synthetic-ai-admin-password");
	const api = async (method, path, data) => {
		const response = await page.request.fetch(origin + path, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic setup returned HTTP ${response.status()}.`);
		const body = await response.text();
		return body ? JSON.parse(body) : null;
	};
	await api("POST", "/api/v1/local-users", { username: "ai-viewer", password: "synthetic-ai-viewer-password" });
	const group = await api("POST", "/api/v1/groups", { name: "AI permissions fixture" });
	await api("POST", `/api/v1/groups/${group.id}/members`, { subject: "ai-viewer" });
	const visible = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "Visible AI project" });
	await api("POST", `/api/v1/projects/${visible.id}/members`, { subject: "ai-viewer", role: "viewer" });
	const hidden = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "Hidden AI project" });
	const environment = (await api("GET", `/api/v1/projects/${visible.id}/environments`)).environments[0];
	const hiddenEnvironment = (await api("GET", `/api/v1/projects/${hidden.id}/environments`)).environments[0];
	const token = await api("POST", `/api/v1/environments/${environment.id}/tokens`, { name: "Synthetic writer", role: "developer", ttl_seconds: 3600 });
	const capture = await page.request.post("http://127.0.0.1:18250/2010-04-01/Accounts/ACsynthetic/Messages.json", {
		headers: { Authorization: `Basic ${Buffer.from(`ACsynthetic:${token.secret}`).toString("base64")}` },
		form: { From: "+15550001111", To: "+15552223333", Body: "Synthetic permission test" },
	});
	check(capture.status() === 201, "Synthetic scoped SMS capture failed.");
	await page.goto(origin + "/settings");
	await page.getByRole("link", { name: /AI providers/ }).click();
	await page.getByRole("button", { name: "Add provider" }).click();
	const provider = page.getByRole("region", { name: "Provider 1" });
	await provider.getByLabel("Provider name").fill("Approved local");
	await provider.getByLabel("Base URL").fill("http://127.0.0.1:19054/v1");
	await provider.getByLabel("Credential environment variable (optional)").fill("MP_AI_KEY_TEST");
	await provider.getByLabel("Model ID").fill("synthetic-model");
	await page.getByRole("button", { name: "Save provider settings" }).click();
	await page.getByText("AI provider settings saved. Connections have not been tested.").waitFor();
	const before = await api("GET", "/api/v1/ai/providers");
	check(before.providers.length === 1 && JSON.stringify(before).includes("MP_AI_KEY_TEST") && !JSON.stringify(before).includes("synthetic-ai-provider-key"), "Administrator settings exposed a key or omitted its reference.");
	const forged = await page.request.put(origin + "/api/v1/ai/providers", { headers: { Origin: "https://other.example.test" }, data: { revision: before.revision, providers: [] }, maxRedirects: 0 });
	check(forged.status() === 403, "A cross-origin local-account update was accepted.");
	const service = await page.context().browser().newContext();
	try {
		for (const method of ["GET", "PUT"]) {
			const denied = await service.request.fetch(origin + "/api/v1/ai/providers", { method, data: method === "PUT" ? { revision: before.revision, providers: [] } : undefined, headers: { Authorization: `Bearer ${token.secret}`, Origin: origin }, maxRedirects: 0 });
			check([302, 303, 401, 403, 404].includes(denied.status()), `A service credential's ${method} provider settings request was accepted.`);
		}
	} finally { await service.close(); }
	const viewer = await page.context().browser().newContext({ viewport: { width: 390, height: 844 } });
	try {
		const target = await viewer.newPage();
		await login(target, "ai-viewer", "synthetic-ai-viewer-password");
		for (const method of ["GET", "PUT"]) {
			const denied = await target.request.fetch(origin + "/api/v1/ai/providers", { method, data: method === "PUT" ? { revision: before.revision, providers: [] } : undefined, headers: { Origin: origin }, maxRedirects: 0 });
			check([401, 403, 404].includes(denied.status()), `A viewer's ${method} provider settings request was accepted.`);
		}
		const hiddenStatus = await target.request.get(origin + `/api/v1/environments/${hiddenEnvironment.id}/ai`);
		check(hiddenStatus.status() === 404, "A viewer accessed another project's AI status.");
		const status = await target.request.get(origin + `/api/v1/environments/${environment.id}/ai`);
		const safe = await status.text();
		check(status.status() === 200 && safe.includes("Approved local") && !safe.includes("MP_AI_KEY_TEST") && !safe.includes("synthetic-ai-provider-key"), "Project AI status exposed credentials or omitted the approved choice.");
		await target.goto(origin + "/settings");
		check(await target.getByRole("link", { name: /AI providers/ }).count() === 0, "A viewer was offered administrator settings.");
		await target.goto(origin + `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(visible.id)}&environment=${encodeURIComponent(environment.id)}`);
		await target.getByRole("button", { name: "SMS", exact: true }).click();
		await target.getByRole("button", { name: /Synthetic permission test/ }).click();
		await target.locator("#ai-provider").waitFor();
		check(await target.getByRole("link", { name: "Configure AI providers" }).count() === 0, "Viewer was offered provider management in the inbox.");
	} finally { await viewer.close(); }
	const stale = await page.context().browser().newContext({ storageState: await page.context().storageState() });
	try {
		const logout = await page.request.post(origin + "/auth/logout", { headers: { Origin: origin }, maxRedirects: 0 });
		check(logout.ok() || [302, 303].includes(logout.status()), "Administrator sign-out failed.");
		const oldSession = await stale.request.put(origin + "/api/v1/ai/providers", { headers: { Origin: origin }, data: { revision: before.revision, providers: [] }, maxRedirects: 0 });
		check([302, 303, 401, 403, 404].includes(oldSession.status()), "A signed-out administrator changed provider settings.");
	} finally { await stale.close(); }
	await login(page, "admin", "synthetic-ai-admin-password");
	const after = await api("GET", "/api/v1/ai/providers");
	check(after.revision === before.revision, "A denied request changed provider settings.");
	return { result: "PASS", checks: ["real local sign-in", "administrator saves a credential reference", "cross-origin denial", "service credential and viewer settings denied", "project isolation", "safe provider disclosure", "revoked administrator session"] };
}
