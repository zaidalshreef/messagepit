/* Run only against disposable workspaces on 8077/8177, 8078/8178 or 8079/8179. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(["http://127.0.0.1:8077", "http://127.0.0.1:8078", "http://127.0.0.1:8079"].includes(origin), "Use only a disposable workspace.");
	const standalone = origin.endsWith(":8079");
	const local = origin.endsWith(":8078");
	const errors = [];
	page.on("pageerror", (error) => errors.push(error.message));
	if (local) {
		await page.goto(origin + "/auth/login");
		await page.getByLabel("Username").fill("admin");
		await page.getByLabel("Password").fill("synthetic-email-admin-password");
		await page.getByRole("button", { name: "Sign in", exact: true }).click();
		await page.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
	}
	const api = async (method, path, data) => {
		const response = await page.request.fetch(origin + path, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic setup failed (${response.status()}).`);
		return response.json();
	};
	let group, project, environment;
	const headers = {};
	if (!standalone) {
		group = await api("POST", "/api/v1/groups", { name: "Synthetic email tags" });
		project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "Synthetic email project" });
		environment = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
		if (local) {
			const token = await api("POST", `/api/v1/environments/${environment.id}/tokens`, { name: "browser capture", role: "developer", ttl_seconds: 3600 });
			headers.Authorization = "Bearer " + token.secret;
		} else headers["X-DevLab-Environment"] = environment.id;
	}
	const port = standalone ? 8179 : local ? 8178 : 8177;
	const send = async (subject, categories) => {
		const response = await page.request.post(`http://127.0.0.1:${port}/v3/mail/send`, { headers, data: {
			from: { email: "sender@example.test" }, subject, categories,
			personalizations: [{ to: [{ email: "recipient@example.test" }] }],
			content: [{ type: "text/plain", value: "Synthetic body" }],
		} });
		check(response.status() === 202, "Synthetic email was not captured.");
	};
	await send("Synthetic categorized email", ["browser-QA", "browser-qa", "مرحبا <literal>"]);
	await send("Synthetic unavailable categories", ["duplicate", "duplicate"]);
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.emulateMedia({ colorScheme: "light", reducedMotion: "reduce" });
	if (standalone) {
		const query = new URLSearchParams({ q: 'tag-exact:"browser-QA"' });
		await page.goto(origin + "/search?" + query);
		await page.getByText("Synthetic categorized email", { exact: true }).first().waitFor();
		check(await page.getByText("Synthetic unavailable categories", { exact: true }).count() === 0, "Standalone tag filter included another message.");
		await page.goto(origin + "/mailbox");
		await page.getByRole("link", { name: /Synthetic unavailable categories/ }).click();
		await page.getByText("Some application tags could not be added. Check the headers in the original email.").waitFor();
	} else {
		await page.goto(origin + `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(environment.id)}`);
		await page.getByRole("button", { name: /Synthetic categorized email/ }).click();
		const detail = page.locator("#project-capture-detail");
		await detail.getByRole("button", { name: "Show emails with tag browser-QA", exact: true }).waitFor();
		await detail.getByRole("button", { name: "Show emails with tag browser-qa", exact: true }).waitFor();
		await detail.getByRole("button", { name: "Show emails with tag مرحبا <literal>" }).waitFor();
		check(await detail.locator("literal").count() === 0, "A category was interpreted as markup.");
		await Promise.all([
			page.waitForResponse((response) => response.url().includes("/messages-by-tag?") && response.status() === 200),
			detail.getByRole("button", { name: "Show emails with tag browser-QA", exact: true }).click(),
		]);
		await page.getByRole("button", { name: /Synthetic unavailable categories/ }).waitFor({ state: "detached" });
		check(await page.getByRole("button", { name: /Synthetic categorized email/ }).count() === 1, "Exact tag filter lost the message.");
		await page.getByRole("button", { name: "Clear filter" }).click();
		await page.getByRole("button", { name: /Synthetic unavailable categories/ }).click();
		await detail.getByText("Some application tags could not be added. Check the headers in the original email.").waitFor();
		await page.setViewportSize({ width: 320, height: 900 });
		await page.emulateMedia({ colorScheme: "dark", reducedMotion: "reduce" });
		await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
		await detail.getByText("تعذّرت إضافة بعض وسوم التطبيق. راجع الترويسات في الرسالة الأصلية.").waitFor();
		const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
		check(layout.scroll <= layout.width && layout.dir === "rtl" && layout.theme === "dark", "Tag warning overflows on Arabic dark mobile.");
		await detail.locator(".devlab-email-tags").scrollIntoViewIfNeeded();
		await page.screenshot({ path: `../sendgrid-category-evidence/${local ? "local" : "open"}-mobile.png` });
	}
	check(errors.length === 0, "Category navigation raised a browser error.");
	return { result: "PASS", mode: standalone ? "standalone" : local ? "local-account" : "open", checks: ["shared tags", "exact filtering", "safe rendering", "unavailable warning"] };
}
