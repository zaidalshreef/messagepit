/* Run only against a disposable open workspace on 127.0.0.1:8048. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(origin === "http://127.0.0.1:8048", "Use only the disposable workspace.");
	const create = async (path, data) => {
		const response = await page.request.post(origin + path, { data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic setup failed (${response.status()}).`);
		return response.json();
	};
	const group = await create("/api/v1/groups", { name: `Settings navigation ${Date.now()}` });
	const project = await create(`/api/v1/groups/${group.id}/projects`, { name: "Navigation project" });
	await create(`/api/v1/groups/${group.id}/projects`, { name: "Other project" });
	const response = await page.request.get(`${origin}/api/v1/projects/${project.id}/environments`);
	check(response.ok(), "Could not read the synthetic environment.");
	const environment = (await response.json()).environments[0];
	const context = await page.context().browser().newContext();
	const target = await context.newPage();
	const errors = [];
	target.on("pageerror", (error) => errors.push(error.message));
	try {
		await target.setViewportSize({ width: 1440, height: 900 });
		await target.goto(`${origin}/settings/projects?group=${encodeURIComponent(group.id)}#integration`);
		await target.getByRole("heading", { name: "Select a project" }).waitFor();
		await target.getByRole("button", { name: "Navigation project" }).click();
		await target.locator("#integration[open]").waitFor();
		check(await target.locator("#integration > summary").evaluate((node) => document.activeElement === node), "Selecting a project did not focus Integration.");
		check((await target.getByLabel("Environment ID", { exact: true }).inputValue()) === environment.id, "Settings showed the wrong environment.");
		await target.waitForURL((url) => url.searchParams.get("project") === project.id && url.searchParams.get("environment") === environment.id);
		await target.locator("main").evaluate((node) => { node.scrollTop = 0; });
		await target.screenshot({ path: "../integration-settings-evidence/settings-desktop.png" });
		const inbox = `${origin}/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(environment.id)}`;
		await target.goto(inbox);
		await target.getByRole("button", { name: "API mocks", exact: true }).click();
		await target.getByRole("link", { name: "Connection details", exact: true }).click();
		await target.locator("#integration[open]").waitFor();
		check((await target.getByLabel("Environment ID", { exact: true }).inputValue()) === environment.id, "API mocks lost the selected environment.");
		await target.goBack();
		await target.getByRole("link", { name: "View connection guide" }).focus();
		await target.keyboard.press("Enter");
		await target.locator("#integration[open]").waitFor();
		check(await target.locator("#integration > summary").evaluate((node) => document.activeElement === node), "Keyboard navigation did not focus the guide.");
		await target.getByRole("link", { name: "Workspace settings" }).click();
		await target.getByRole("link", { name: /Integration/ }).click();
		await target.locator("#integration[open]").waitFor();
		check((await target.getByLabel("Environment ID", { exact: true }).inputValue()) === environment.id, "Settings did not retain the selected environment.");
		await target.goto(`${origin}/settings/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=missing#integration`);
		await target.getByRole("alert").getByText("This environment is unavailable or you no longer have access.").waitFor();
		check(await target.getByLabel("Environment ID", { exact: true }).count() === 0, "An invalid environment showed connection details.");
		await target.goto(inbox);
		await target.setViewportSize({ width: 320, height: 900 });
		await target.emulateMedia({ colorScheme: "dark" });
		await target.getByRole("button", { name: "التبديل إلى العربية" }).click();
		await target.getByRole("link", { name: "عرض دليل الربط" }).click();
		await target.locator("#integration[open]").waitFor();
		check(await target.getByLabel("معرّف البيئة", { exact: true }).inputValue() === environment.id, "Arabic guidance lost the environment.");
		const layout = await target.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
		check(layout.scroll <= layout.width && layout.dir === "rtl" && layout.theme === "dark", "Arabic mobile settings overflowed or used the wrong direction or theme.");
		await target.screenshot({ path: "../integration-settings-evidence/settings-mobile-arabic-dark.png" });
		check(errors.length === 0, `Unexpected browser errors: ${errors.join(", ")}`);
	} finally {
		await context.close();
	}
	return { result: "PASS", checks: ["settings project selection", "API mock shortcut", "keyboard focus", "invalid environment", "settings entry", "Arabic mobile dark"] };
}
