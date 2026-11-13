/* Read synthetic fixtures from the disposable local-account instance created by verify-populated-workspace.py. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const url = new URL(page.url());
	check(url.hostname === "127.0.0.1" && url.protocol === "http:", "Use only the disposable loopback fixture.");
	const origin = url.origin;
	const errors = [];
	page.on("pageerror", (error) => errors.push(error.message));
	const login = async (target, username) => {
		await target.goto(origin + "/auth/login");
		await target.getByLabel("Username").fill(username);
		await target.getByLabel("Password").fill("synthetic-populated-workspace-password");
		await target.getByRole("button", { name: "Sign in" }).click();
		await target.waitForURL((next) => !next.pathname.startsWith("/auth/login"));
	};
	await page.setViewportSize({ width: 1440, height: 900 });
	await login(page, "admin");
	await page.goto(origin + "/settings");
	await page.getByRole("link", { name: /Groups and members/ }).click();
	await page.getByRole("button", { name: "Synthetic group 01 فريق" }).click();
	for (const username of ["viewer-01", "developer-01", "manager-01", "observer-01"]) {
		await page.getByText(username, { exact: true }).waitFor();
	}
	await page.getByRole("link", { name: "Workspace settings" }).click();
	await page.getByRole("link", { name: /Accounts/ }).click();
	await page.locator("#local-accounts").getByText("viewer-01", { exact: false }).waitFor();
	check(await page.locator("#local-accounts li").count() >= 10, "The populated local account list is incomplete.");
	await page.getByLabel("Username", { exact: true }).fill("ui-fixture-user");
	await page.getByLabel("Temporary password").fill("synthetic-populated-workspace-password");
	await page.getByRole("button", { name: "Create user" }).click();
	await page.getByRole("status").getByText("User created. Add them to a group and grant project access separately.").waitFor();
	await page.goto(origin + "/groups");
	await page.getByLabel("Group name").fill("Synthetic UI group");
	await page.getByRole("button", { name: "Create group" }).click();
	await page.getByRole("heading", { name: "Synthetic UI group" }).waitFor();
	await page.getByLabel("Username or member subject ID").fill("ui-fixture-user");
	await page.getByRole("button", { name: "Add member" }).click();
	await page.getByText("ui-fixture-user", { exact: true }).waitFor();
	await page.goto(origin + "/settings/projects");
	await page.getByLabel("Group", { exact: true }).selectOption({ label: "Synthetic UI group" });
	await page.getByLabel("New project").fill("Synthetic UI project");
	await page.getByRole("button", { name: "Create", exact: true }).click();
	await page.getByRole("heading", { name: "Synthetic UI project" }).waitFor();
	await page.getByText("Project access and environments", { exact: true }).click();
	await page.getByLabel("New environment").fill("Synthetic UI QA");
	await page.getByRole("button", { name: "Add environment" }).click();
	await page.getByLabel("Environment", { exact: true }).locator("option").filter({ hasText: "Synthetic UI QA" }).waitFor({ state: "attached" });
	await page.getByLabel("Group member", { exact: true }).selectOption({ label: "ui-fixture-user" });
	await page.getByLabel("Project role", { exact: true }).selectOption("developer");
	await page.getByRole("button", { name: "Grant", exact: true }).click();
	await page.locator(".devlab-project-overview li").filter({ hasText: "ui-fixture-user" }).getByText("Developer").waitFor();
	await page.goto(origin + "/workspace");
	await page.getByRole("link", { name: /Synthetic G01 P01/ }).waitFor();
	check(await page.locator(".devlab-project-card").count() >= 4, "The populated project grid is incomplete.");
	await page.getByRole("searchbox", { name: "Find a project" }).fill("Synthetic G01 P01");
	check(await page.locator(".devlab-project-card").count() === 1, "Project search did not narrow the populated grid.");
	await page.getByRole("link", { name: /Synthetic G01 P01/ }).click();
	await page.getByRole("button", { name: "Change", exact: true }).click();
	await page.getByLabel("Environment", { exact: true }).selectOption({ label: "default" });
	await page.getByRole("button", { name: "Done", exact: true }).click();
	await page.getByRole("button", { name: "API mocks", exact: true }).click();
	await page.getByText("/synthetic/mock", { exact: true }).waitFor();
	await page.getByRole("button", { name: "Captured data", exact: true }).click();
	const rows = page.locator("#project-capture-list button.list-group-item");
	await rows.nth(49).waitFor();
	check(await rows.count() === 50, "The populated first page does not show 50 emails.");
	await page.getByRole("button", { name: "Next", exact: true }).click();
	await page.waitForFunction(() => document.querySelectorAll("#project-capture-list button.list-group-item").length === 26);
	await page.getByRole("textbox", { name: "Search captured data" }).fill("seed-g01-p01-e01-m037");
	await page.getByRole("button", { name: "Search", exact: true }).click();
	await page.getByRole("button", { name: /seed-g01-p01-e01 email 037/ }).click();
	const metadata = page.locator("#project-capture-detail .devlab-capture-metadata");
	await metadata.getByText("seed-g01-p01-e01-m037", { exact: true }).waitFor();
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark" });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
	check(layout.scroll <= layout.width && layout.dir === "rtl" && layout.theme === "dark", "The populated Arabic mobile inbox overflowed.");
	const viewerContext = await page.context().browser().newContext();
	try {
		const viewer = await viewerContext.newPage();
		await login(viewer, "ui-fixture-user");
		await viewer.goto(origin + "/workspace");
		await viewer.getByRole("link", { name: /Synthetic UI project/ }).waitFor();
		check(await viewer.locator(".devlab-project-card").count() === 1, "UI-created user saw ungranted projects.");
		await viewer.getByRole("link", { name: /Synthetic UI project/ }).click();
		await viewer.getByRole("button", { name: "Change", exact: true }).click();
		await viewer.getByLabel("Environment", { exact: true }).selectOption({ label: "Synthetic UI QA" });
		await viewer.getByText("No captured records yet.").waitFor();
		check(await viewer.locator(".devlab-scope-current").getByText("Synthetic UI QA", { exact: true }).isVisible(), "UI-created environment was unavailable to its project member.");
		await viewer.context().clearCookies();
		await login(viewer, "viewer-01");
		await viewer.goto(origin + "/workspace");
		await viewer.getByRole("link", { name: /Synthetic G01 P01/ }).waitFor();
		check(await viewer.locator(".devlab-project-card").count() === 1, "Viewer saw projects outside its grant.");
		check(await viewer.getByText("Synthetic group 02 فريق").count() === 0, "Viewer saw another group.");
	} finally {
		await viewerContext.close();
	}
	check(errors.length === 0, `Unexpected browser errors: ${errors.join(", ")}`);
	return { result: "PASS", checks: ["group and account lists", "create user, group, project and environment", "grant project role", "project search", "environment mock", "email pagination", "metadata search", "viewer visibility", "Arabic mobile dark"] };
}
