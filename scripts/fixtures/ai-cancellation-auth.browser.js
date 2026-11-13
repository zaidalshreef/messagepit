/* Run only against the disposable local-account workspace on 8054. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(origin === "http://127.0.0.1:8054", "Use only the disposable local-account workspace.");
	const control = "http://127.0.0.1:19054";
	const state = async () => {
		const response = await page.request.get(control + "/__fixture/state");
		check(response.ok(), "Synthetic provider is unavailable.");
		const value = await response.json();
		check(value.fixture === "synthetic-ai-capacity", "Unexpected provider fixture.");
		return value;
	};
	const waitFor = async (predicate, timeout = 4000) => {
		const deadline = Date.now() + timeout;
		while (Date.now() < deadline) {
			if (await predicate()) return true;
			await page.waitForTimeout(50);
		}
		return false;
	};
	const login = async (username, password) => {
		await page.goto(origin + "/auth/login");
		await page.getByLabel("Username").fill(username);
		await page.getByLabel("Password").fill(password);
		await page.getByRole("button", { name: "Sign in" }).click();
		await page.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
	};
	const api = async (method, path, data) => {
		const response = await page.request.fetch(origin + path, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic setup returned HTTP ${response.status()}.`);
		const body = await response.text();
		return body ? JSON.parse(body) : null;
	};
	check((await state()).started === 0, "Use a fresh synthetic provider.");
	await login("admin", "synthetic-ai-admin-password");
	await api("POST", "/api/v1/local-users", { username: "ai-viewer", password: "synthetic-viewer-password" });
	const group = await api("POST", "/api/v1/groups", { name: "AI cancellation fixture" });
	await api("POST", `/api/v1/groups/${group.id}/members`, { subject: "ai-viewer" });
	const project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "Visible AI project" });
	await api("POST", `/api/v1/projects/${project.id}/members`, { subject: "ai-viewer", role: "viewer" });
	const first = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
	const second = await api("POST", `/api/v1/projects/${project.id}/environments`, { name: "AI QA" });
	const hidden = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "Private AI project" });
	const hiddenEnv = (await api("GET", `/api/v1/projects/${hidden.id}/environments`)).environments[0];
	const captures = [];
	for (const [index, environment] of [first, second, hiddenEnv].entries()) {
		const base = `/api/v1/environments/${environment.id}`;
		const token = await api("POST", base + "/tokens", { name: "Synthetic writer", role: "developer", ttl_seconds: 3600 });
		const response = await page.request.post("http://127.0.0.1:18107/v3/mail/send", {
			headers: { Authorization: `Bearer ${token.secret}` },
			data: { from: { email: "sender@example.test" }, subject: `Synthetic scoped AI ${index}`, personalizations: [{ to: [{ email: "recipient@example.test" }] }], content: [{ type: "text/plain", value: "synthetic capacity payload" }] },
		});
		check(response.status() === 202, "Could not create a synthetic scoped capture.");
		const records = (await api("GET", base + "/messages")).messages;
		check(records.length === 1, "Expected one synthetic capture per environment.");
		captures.push(records[0].ID);
	}
	await api("POST", "/auth/logout");
	await login("ai-viewer", "synthetic-viewer-password");
	const url = `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(first.id)}`;
	await page.goto(origin + url);
	const aborted = [];
	page.on("requestfailed", (request) => {
		if (request.method() === "POST" && /\/(summary|test-ideas)$/.test(request.url())) aborted.push(request.url());
	});
	const detail = page.locator("#project-capture-detail");
	await page.getByRole("button", { name: /Synthetic scoped AI 0/ }).click();
	await detail.getByRole("heading", { name: "Synthetic scoped AI 0" }).waitFor();
	await detail.locator("#ai-provider").selectOption("default");
	await detail.locator("#ai-model").selectOption("synthetic-model");
	const pending = [];
	let outcomes;
	try {
		await detail.getByRole("button", { name: "Summarize with AI" }).click();
		check(await waitFor(async () => (await state()).started === 1), "The first scoped request did not start.");
		await page.getByRole("button", { name: "Change", exact: true }).click();
		await page.getByLabel("Environment", { exact: true }).selectOption(second.id);
		check(await waitFor(async () => aborted.length === 1), "Changing environments did not abort the AI request.");
		await page.getByRole("button", { name: /Synthetic scoped AI 1/ }).click();
		await detail.getByRole("heading", { name: "Synthetic scoped AI 1" }).waitFor();
		await detail.locator("#ai-provider").selectOption("default");
		await detail.locator("#ai-model").selectOption("synthetic-model");
		await detail.getByRole("button", { name: "Suggest test ideas" }).click();
		check(await waitFor(async () => (await state()).started === 2), "The second scoped request did not start.");
		await page.getByRole("link", { name: "Settings", exact: true }).click();
		check(await waitFor(async () => aborted.length === 2), "Leaving the inbox did not abort its AI request.");
		const choice = { provider: "default", model: "synthetic-model" };
		const base = origin + `/api/v1/environments/${encodeURIComponent(second.id)}/messages/${encodeURIComponent(captures[1])}/`;
		const denied = await page.request.post(origin + `/api/v1/environments/${encodeURIComponent(hiddenEnv.id)}/messages/${encodeURIComponent(captures[2])}/summary`, { data: choice, headers: { Origin: origin } });
		check(denied.status() === 404 && (await state()).started === 2, "An ungranted capture reached the provider.");
		for (let index = 0; index < 4; index++) pending.push(page.request.post(base + "summary", { data: choice, headers: { Origin: origin }, timeout: 20000 }));
		check(await waitFor(async () => (await state()).started === 6), "Canceled scoped requests retained AI capacity.");
	} finally {
		await page.request.post(control + "/__fixture/release");
		outcomes = await Promise.allSettled(pending);
	}
	check(outcomes.length === 4 && outcomes.every((result) => result.status === "fulfilled" && result.value.status() === 200), "Replacement scoped requests did not complete.");
	return { result: "PASS", checks: ["local viewer", "environment switch cancellation", "navigation cancellation", "cross-project denial", "released capacity"] };
}
