/* Run only in the disposable local workspace created by the verifier. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(["http://127.0.0.1:8053", "http://127.0.0.1:8054"].includes(origin), "Use only the disposable template workspace.");
	const local = origin.endsWith(":8054");
	const errors = [];
	page.on("pageerror", (error) => errors.push(error.message));
	const login = async (target, username, password) => {
		await target.goto(origin + "/auth/login");
		await target.getByLabel("Username").fill(username);
		await target.getByLabel("Password").fill(password);
		await target.getByRole("button", { name: "Sign in", exact: true }).click();
		await target.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
	};
	if (local) await login(page, "admin", "synthetic-loop-admin-password");
	const api = async (method, target, data, expected = 200) => {
		const response = await page.request.fetch(origin + target, { method, data, headers: { Origin: origin } });
		check(response.status() === expected, "Synthetic API returned " + response.status() + " for " + method);
		const text = await response.text();
		return text && response.headers()["content-type"]?.includes("application/json") ? JSON.parse(text) : null;
	};
	if (local) await api("POST", "/api/v1/local-users", { username: "loop-viewer", password: "synthetic-loop-viewer-password" }, 201);
	const group = await api("POST", "/api/v1/groups", { name: "Synthetic loop workspace" }, 201);
	if (local) await api("POST", "/api/v1/groups/" + group.id + "/members", { subject: "loop-viewer" }, 204);
	const project = await api("POST", "/api/v1/groups/" + group.id + "/projects", { name: "Loop tests" }, 201);
	const otherProject = await api("POST", "/api/v1/groups/" + group.id + "/projects", { name: "Other project" }, 201);
	if (local) await api("POST", "/api/v1/projects/" + project.id + "/members", { subject: "loop-viewer", role: "viewer" }, 204);
	const environment = (await api("GET", "/api/v1/projects/" + project.id + "/environments")).environments[0].id;
	const other = (await api("GET", "/api/v1/projects/" + otherProject.id + "/environments")).environments[0].id;
	const endpoint = "/api/v1/environments/" + environment + "/email-templates";
	const workspace = "/projects?group=" + encodeURIComponent(group.id) + "&project=" + encodeURIComponent(project.id) + "&environment=" + encodeURIComponent(environment);
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.emulateMedia({ colorScheme: "light", reducedMotion: "reduce" });
	await page.goto(origin + workspace);
	await page.getByRole("button", { name: "Email templates", exact: true }).click();
	await page.getByRole("button", { name: "New template", exact: true }).click();
	const example = page.getByText("{{#each items}}{{.}}{{/each}}", { exact: true });
	await example.waitFor();
	check(await example.getAttribute("dir") === "ltr", "The syntax example has no left-to-right direction.");
	await page.getByLabel("Template name").fill("Synthetic list");
	await page.getByLabel("Email subject").fill("Receipt");
	await page.getByLabel("Plain text body").fill("Items: {{#each items}}[{{.}}]{{/each}}");
	await page.getByLabel("HTML body").fill("<p>{{#each items}}<b>{{.}}</b>{{/each}}</p>");
	const data = page.getByLabel("Test data (JSON)");
	await data.fill('{"items":["<bread>","tea"]}');
	await page.getByRole("button", { name: "Render preview" }).click();
	const frame = page.frameLocator('iframe[title="Email preview"]');
	await frame.locator("b").first().waitFor();
	check(await frame.locator("b").nth(0).textContent() === "<bread>" && await frame.locator("b").nth(1).textContent() === "tea", "The preview did not render and escape the list.");
	await example.scrollIntoViewIfNeeded();
	await page.screenshot({ path: "loop-desktop.png" });
	await data.fill('{"items":"not an array"}');
	await page.getByRole("button", { name: "Render preview" }).click();
	await page.getByRole("alert").getByText("Unable to render this template. Check its syntax and test data.").waitFor();
	await data.fill('{"items":["<bread>","tea"]}');
	await page.getByRole("button", { name: "Render preview" }).click();
	await frame.locator("b").first().waitFor();
	await page.getByRole("button", { name: "Save template" }).click();
	await page.getByText("Template saved. Use its ID or application reference in your test application.").waitFor();
	const saved = (await api("GET", endpoint)).templates.find((item) => item.name === "Synthetic list");
	check(!!saved, "The loop template was not saved.");
	await api("GET", "/api/v1/environments/" + other + "/email-templates/" + saved.id, undefined, 404);
	if (local) {
		const viewer = await page.context().browser().newContext();
		try {
			const target = await viewer.newPage();
			await login(target, "loop-viewer", "synthetic-loop-viewer-password");
			await target.goto(origin + workspace);
			await target.getByRole("button", { name: "Email templates", exact: true }).click();
			await target.getByRole("button", { name: /Synthetic list/ }).click();
			check(await target.getByLabel("Plain text body").isDisabled(), "The viewer could edit the loop template.");
			await target.getByLabel("Test data (JSON)").fill('{"items":["viewer"]}');
			await target.getByRole("button", { name: "Render preview" }).click();
			await target.frameLocator('iframe[title="Email preview"]').getByText("viewer", { exact: true }).waitFor();
		} finally { await viewer.close(); }
	}
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark", reducedMotion: "reduce" });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	await page.getByText("لتكرار المحتوى لكل عنصر في قائمة، استخدم:").waitFor();
	await example.scrollIntoViewIfNeeded();
	const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
	check(layout.scroll <= layout.width && layout.dir === "rtl" && layout.theme === "dark", "The loop example overflows in Arabic dark mode.");
	await page.screenshot({ path: "loop-mobile.png" });
	check(errors.length === 0, "The template screen raised a page error.");
	return { result: "PASS", mode: local ? "local" : "open", checks: ["saved preview", "invalid-data recovery", "escaping", "scope", "viewer", "Arabic mobile"] };
}
