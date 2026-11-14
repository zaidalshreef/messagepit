/* Run only against the disposable local-account workspace on 127.0.0.1:8068. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = "http://127.0.0.1:8068";
	check(new URL(page.url()).origin === origin, "Use only the disposable retention workspace.");
	await page.context().clearCookies();
	await page.goto(origin + "/auth/login");
	await page.evaluate(() => localStorage.clear());
	await page.goto(origin + "/auth/login");
	await page.getByLabel("Username", { exact: true }).fill("admin");
	await page.getByLabel("Password", { exact: true }).fill("synthetic-retention-admin-password");
	await page.getByRole("button", { name: "Sign in", exact: true }).click();
	await page.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
	const call = async (method, path, data) => {
		const response = await page.request.fetch(origin + path, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic setup failed (${response.status()}).`);
		const body = await response.text();
		return body ? JSON.parse(body) : null;
	};
	const suffix = Date.now().toString(36);
	const group = await call("POST", "/api/v1/groups", { name: `Retention baseline ${suffix}` });
	const project = await call("POST", `/api/v1/groups/${group.id}/projects`, { name: `Retention baseline ${suffix}` });
	const first = (await call("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
	await page.goto(origin + `/settings/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(first.id)}`);
	await page.locator("#environment-settings > summary").click();
	const panel = page.locator("#retention-title").locator("../..");
	await panel.getByRole("heading", { name: "Automatic cleanup" }).waitFor();
	let drop = true;
	await page.route("**/retention", async (route) => {
		if (drop && route.request().method() === "PUT") { drop = false; await route.fetch(); await route.abort("failed"); }
		else await route.continue();
	});
	await panel.getByLabel("Keep records for (hours)").fill("12");
	await panel.getByRole("button", { name: "Save retention" }).click();
	await panel.getByRole("alert").getByText("Could not confirm whether cleanup was saved. The current setting is shown. Review it before saving again.").waitFor({ timeout: 5000 });
	check(await panel.getByLabel("Keep records for (hours)").inputValue() === "12", "The committed setting was not reloaded.");
	check((await call("GET", `/api/v1/environments/${first.id}/retention`)).max_age_seconds === 43200, "The synthetic save did not commit.");
	await page.unroute("**/retention");
	return { result: "PASS", checks: ["lost committed save", "current value reloaded", "unknown outcome reported"] };
}
