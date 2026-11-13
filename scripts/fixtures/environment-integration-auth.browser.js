/* Run only against the disposable local-account workspace on 127.0.0.1:8045. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(origin === "http://127.0.0.1:8045", "Use only the disposable local-account workspace.");
	const login = async (target, username, password) => {
		await target.goto(origin + "/auth/login");
		await target.getByLabel("Username").fill(username);
		await target.getByLabel("Password").fill(password);
		await target.getByRole("button", { name: "Sign in" }).click();
		await target.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
	};
	await login(page, "admin", "synthetic-links-admin-password");
	const call = async (method, path, data) => {
		const response = await page.request.fetch(origin + path, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic setup failed (${response.status()}).`);
		const body = await response.text();
		return body ? JSON.parse(body) : null;
	};
	await call("POST", "/api/v1/local-users", { username: "integration-viewer", password: "synthetic-viewer-password" });
	const group = await call("POST", "/api/v1/groups", { name: "Integration fixture" });
	await call("POST", `/api/v1/groups/${group.id}/members`, { subject: "integration-viewer" });
	const project = await call("POST", `/api/v1/groups/${group.id}/projects`, { name: "Visible integration" });
	await call("POST", `/api/v1/projects/${project.id}/members`, { subject: "integration-viewer", role: "viewer" });
	const first = (await call("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
	const second = await call("POST", `/api/v1/projects/${project.id}/environments`, { name: "Integration QA" });
	const hidden = await call("POST", `/api/v1/groups/${group.id}/projects`, { name: "Private integration" });
	const hiddenEnvironment = (await call("GET", `/api/v1/projects/${hidden.id}/environments`)).environments[0];
	const url = `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(first.id)}`;
	await page.goto(origin + url);
	check(await page.getByRole("button", { name: "Integration", exact: true }).count() === 0, "Integration is duplicated in the inbox.");
	await page.getByRole("link", { name: "View connection guide" }).click();
	await page.locator("#integration[open]").waitFor();
	check(await page.locator("#integration > summary").evaluate((element) => document.activeElement === element), "Connection guidance did not receive focus.");
	const guide = page.locator("#integration .devlab-connection-guide");
	check(await guide.getByText(/A viewer credential can read captures but cannot send them\./).isVisible(), "The capture role guidance is missing.");
	check((await guide.getByLabel("Environment ID", { exact: true }).inputValue()) === first.id, "The guide did not show the first environment.");
	await page.getByLabel("Environment", { exact: true }).selectOption(second.id);
	await page.waitForFunction((id) => document.querySelector('#integration input[aria-label="Environment ID"]')?.value === id, second.id);
	check((await guide.getByLabel("Environment ID", { exact: true }).inputValue()) !== first.id, "The old environment remained in the guide.");
	await page.waitForURL((url) => url.searchParams.get("environment") === second.id);
	await page.reload();
	await page.locator("#integration[open]").waitFor();
	check((await guide.getByLabel("Environment ID", { exact: true }).inputValue()) === second.id, "Reload lost the selected environment.");
	await page.getByRole("button", { name: "Private integration" }).click();
	await page.waitForFunction((id) => document.querySelector('#integration input[aria-label="Environment ID"]')?.value === id, hiddenEnvironment.id);
	await page.getByRole("button", { name: "Visible integration" }).click();
	await page.waitForFunction((id) => document.querySelector('#integration input[aria-label="Environment ID"]')?.value === id, second.id);
	await page.getByLabel("Environment", { exact: true }).selectOption(second.id);
	await page.waitForFunction((id) => document.querySelector('#integration input[aria-label="Environment ID"]')?.value === id, second.id);
	await guide.getByRole("button", { name: "Manage service credentials" }).click();
	await page.locator("#environment-settings[open]").waitFor();
	check(page.url().includes(encodeURIComponent(second.id)), "The credential link lost its environment.");
	await page.getByRole("link", { name: "Workspace settings" }).click();
	await page.getByRole("link", { name: /Integration/ }).click();
	await page.locator("#integration[open]").waitFor();
	check((await guide.getByLabel("Environment ID", { exact: true }).inputValue()) === second.id, "Settings lost the selected environment.");
	const viewer = await page.context().browser().newContext();
	try {
		const target = await viewer.newPage();
		await login(target, "integration-viewer", "synthetic-viewer-password");
		await target.goto(origin + url);
		await target.getByRole("link", { name: "View connection guide" }).click();
		await target.getByText("Ask a project administrator to issue a service credential.").waitFor();
		check((await target.getByRole("button", { name: "Manage service credentials" }).count()) === 0, "Viewer was offered credential administration.");
		await target.goto(origin + `/settings/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(hidden.id)}&environment=${encodeURIComponent(hiddenEnvironment.id)}#integration`);
		await target.getByRole("alert").getByText("This project is unavailable or you no longer have access.").waitFor();
		check(await target.locator("#integration").count() === 0, "A viewer saw the hidden project's connection guide.");
		const denied = await target.request.get(origin + `/api/v1/environments/${hiddenEnvironment.id}/messages`);
		check(denied.status() === 404, "Viewer accessed another project's environment.");
	} finally {
		await viewer.close();
	}
	return { result: "PASS", checks: ["local accounts", "project and environment switching", "credential settings navigation", "viewer permissions", "project isolation"] };
}
