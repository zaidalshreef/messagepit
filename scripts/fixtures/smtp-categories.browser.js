/* Run only against disposable workspaces on 8077, 8078 or 8079. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(["http://127.0.0.1:8077", "http://127.0.0.1:8078", "http://127.0.0.1:8079"].includes(origin), "Use only a disposable SMTP workspace.");
	const local = origin.endsWith(":8078");
	const standalone = origin.endsWith(":8079");
	const errors = [];
	page.on("pageerror", (error) => errors.push(error.message));
	if (local) {
		await page.goto(origin + "/auth/login");
		await page.getByLabel("Username").fill("admin");
		await page.getByLabel("Password").fill("synthetic-smtp-category-admin-password");
		await page.getByRole("button", { name: "Sign in", exact: true }).click();
		await page.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
	}
	const get = async (path) => {
		const response = await page.request.get(origin + path);
		check(response.ok(), "Synthetic fixture lookup failed.");
		return response.json();
	};
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.emulateMedia({ colorScheme: "light", reducedMotion: "reduce" });
	if (standalone) {
		const query = new URLSearchParams({ q: 'tag-exact:"browser-QA"' });
		await page.goto(origin + "/search?" + query);
		await page.getByText("Synthetic SMTP categories", { exact: true }).first().waitFor();
		check(await page.getByText("Synthetic SMTP single category", { exact: true }).count() === 0, "Standalone tag filter included another message.");
		await page.goto(origin + "/mailbox");
		await page.getByRole("link", { name: /Synthetic SMTP unavailable categories/ }).click();
		await page.getByText("Some application tags could not be added. Check the headers in the original email.").waitFor();
		await page.locator(".tags-badge").filter({ hasText: "preserved" }).first().waitFor();
	} else {
		let group = "__messagepit_legacy_group__", project = "__messagepit_legacy_project__", environment = "__messagepit_legacy_environment__";
		if (local) {
			group = (await get("/api/v1/groups")).groups.find((item) => item.name === "SMTP category fixture").id;
			project = (await get(`/api/v1/groups/${group}/projects`)).projects.find((item) => item.name === "SMTP category project").id;
			environment = (await get(`/api/v1/projects/${project}/environments`)).environments[0].id;
		}
		await page.goto(origin + `/projects?group=${encodeURIComponent(group)}&project=${encodeURIComponent(project)}&environment=${encodeURIComponent(environment)}`);
		await page.getByRole("button", { name: /Synthetic SMTP categories/ }).click();
		const detail = page.locator("#project-capture-detail");
		await detail.getByRole("button", { name: "Show emails with tag browser-QA", exact: true }).waitFor();
		await detail.getByRole("button", { name: "Show emails with tag browser-qa", exact: true }).waitFor();
		await detail.getByRole("button", { name: "Show emails with tag مرحبا <literal>" }).waitFor();
		check(await detail.locator("literal").count() === 0, "A category was interpreted as markup.");
		await Promise.all([
			page.waitForResponse((response) => response.url().includes("/messages-by-tag?") && response.status() === 200),
			detail.getByRole("button", { name: "Show emails with tag browser-QA", exact: true }).click(),
		]);
		await page.getByRole("button", { name: /Synthetic SMTP single category/ }).waitFor({ state: "detached" });
		check(await page.getByRole("button", { name: /Synthetic SMTP categories/ }).count() === 1, "Category filter lost the message.");
		await page.getByRole("button", { name: "Clear filter" }).click();
		await page.getByRole("button", { name: /Synthetic SMTP unavailable categories/ }).click();
		await detail.getByText("Some application tags could not be added. Check the headers in the original email.").waitFor();
		await detail.getByRole("button", { name: "Show emails with tag preserved" }).waitFor();
		await page.setViewportSize({ width: 320, height: 900 });
		await page.emulateMedia({ colorScheme: "dark", reducedMotion: "reduce" });
		await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
		await detail.getByText("تعذّرت إضافة بعض وسوم التطبيق. راجع الترويسات في الرسالة الأصلية.").waitFor();
		const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
		check(layout.scroll <= layout.width && layout.dir === "rtl" && layout.theme === "dark", "SMTP tag warning overflows on Arabic dark mobile.");
		await detail.locator(".devlab-email-tags").scrollIntoViewIfNeeded();
		await page.screenshot({ path: `../smtp-category-evidence/${local ? "local" : "open"}-mobile.png` });
	}
	check(errors.length === 0, "SMTP category navigation raised a browser error.");
	return { result: "PASS", mode: standalone ? "standalone" : local ? "local-account" : "open", checks: ["SMTP category tags", "exact filtering", "literal rendering", "unavailable warning"] };
}
