/* Run only against disposable workspaces on 8077/8177 or 8078/8178. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(["http://127.0.0.1:8077", "http://127.0.0.1:8078"].includes(origin), "Use only a disposable workspace.");
	const open = origin.endsWith(":8077");
	const errors = [];
	page.on("pageerror", (error) => errors.push(error.message));
	const login = async (target, username, password) => {
		await target.goto(origin + "/auth/login");
		await target.getByLabel("Username").fill(username);
		await target.getByLabel("Password").fill(password);
		await target.getByRole("button", { name: "Sign in", exact: true }).click();
		await target.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
	};
	if (!open) await login(page, "admin", "synthetic-mock-admin-password");
	const api = async (method, path, data) => {
		const response = await page.request.fetch(origin + path, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic setup failed (${response.status()}).`);
		const body = await response.text();
		return body ? JSON.parse(body) : null;
	};
	if (!open) await api("POST", "/api/v1/local-users", { username: "tag-viewer", password: "synthetic-viewer-password" });
	const group = await api("POST", "/api/v1/groups", { name: "Synthetic tags" });
	if (!open) await api("POST", `/api/v1/groups/${group.id}/members`, { subject: "tag-viewer" });
	const project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "Tagging fixture" });
	if (!open) await api("POST", `/api/v1/projects/${project.id}/members`, { subject: "tag-viewer", role: "viewer" });
	const environment = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
	const headers = {};
	if (open) headers["X-DevLab-Environment"] = environment.id;
	else {
		const token = await api("POST", `/api/v1/environments/${environment.id}/tokens`, { name: "synthetic browser", role: "developer", ttl_seconds: 3600 });
		headers.Authorization = "Bearer " + token.secret;
	}
	for (const subject of ["Tagged synthetic email", "Other synthetic email"]) {
		const sent = await page.request.post(`http://127.0.0.1:${open ? 8177 : 8178}/v3/mail/send`, {
			headers,
			data: { from: { email: "sender@example.test" }, subject, personalizations: [{ to: [{ email: "recipient@example.test" }] }], content: [{ type: "text/plain", value: "Synthetic body" }] },
		});
		check(sent.status() === 202, "Synthetic email was not captured.");
	}
	const applicationTag = "application / مرحبا";
	const applicationHeaders = open ? { "X-DevLab-Environment": environment.id } : { "X-Postmark-Server-Token": headers.Authorization.slice("Bearer ".length) };
	const applicationSend = await page.request.post(`http://127.0.0.1:${open ? 8177 : 8178}/email`, {
		headers: applicationHeaders,
		data: { From: "sender@example.test", To: "recipient@example.test", Subject: "Application tagged email", TextBody: "Synthetic body", Tag: applicationTag },
	});
	check(applicationSend.status() === 200, "Application tag was not captured.");
	const workspace = `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(environment.id)}`;
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.emulateMedia({ colorScheme: "light", reducedMotion: "reduce" });
	await page.goto(origin + workspace);
	await page.getByRole("button", { name: /Tagged synthetic email/ }).click();
	const detail = page.locator("#project-capture-detail");
	await detail.getByText("No tags on this email.").waitFor();
	const tag = "مرحبا <synthetic>";
	await detail.getByLabel("New email tag").fill(tag);
	await detail.getByRole("button", { name: "Add tag", exact: true }).click();
	await detail.getByRole("button", { name: `Show emails with tag ${tag}`, exact: true }).waitFor();
	check(await detail.locator("synthetic").count() === 0, "Tag text was interpreted as markup.");
	await page.screenshot({ path: `../application-email-tags-evidence/${open ? "open" : "local"}-desktop.png` });
	await Promise.all([
		page.waitForResponse((response) => response.url().includes("/messages-by-tag?") && response.status() === 200),
		detail.getByRole("button", { name: `Show emails with tag ${tag}`, exact: true }).click(),
	]);
	await page.getByText("Filtered by tag:").waitFor();
	check(await page.getByRole("button", { name: /Tagged synthetic email/ }).count() === 1, "Matching email is missing from tag filter.");
	check(await page.getByRole("button", { name: /Other synthetic email/ }).count() === 0, "Tag filter included an unrelated email.");
	await page.getByRole("button", { name: "Clear filter", exact: true }).click();
	await page.getByRole("button", { name: /Other synthetic email/ }).waitFor();
	await page.getByRole("button", { name: /Application tagged email/ }).click();
	await detail.getByRole("button", { name: `Show emails with tag ${applicationTag}`, exact: true }).waitFor();
	await Promise.all([
		page.waitForResponse((response) => response.url().includes("/messages-by-tag?") && response.status() === 200),
		detail.getByRole("button", { name: `Show emails with tag ${applicationTag}`, exact: true }).click(),
	]);
	check(await page.getByRole("button", { name: /Application tagged email/ }).count() === 1, "Application tag was not available in the shared filter.");
	check(await page.getByRole("button", { name: /Other synthetic email/ }).count() === 0, "Application tag filter included an unrelated email.");
	await page.getByRole("button", { name: "Clear filter", exact: true }).click();
	await page.getByRole("button", { name: /Tagged synthetic email/ }).waitFor();
	await page.getByRole("button", { name: /Tagged synthetic email/ }).click();
	await detail.getByRole("button", { name: `Show emails with tag ${tag}`, exact: true }).waitFor();
	await detail.getByLabel("New email tag").fill("x".repeat(1001));
	await detail.getByRole("button", { name: "Add tag", exact: true }).click();
	await detail.getByRole("alert").getByText(/up to 1,000 characters/).waitFor();
	await detail.getByLabel("New email tag").fill("long-" + "م".repeat(160));
	await detail.getByRole("button", { name: "Add tag", exact: true }).click();
	await detail.getByRole("button", { name: /^Show emails with tag long-/ }).waitFor();
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark", reducedMotion: "reduce" });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	await detail.getByRole("heading", { name: "الوسوم", exact: true }).waitFor();
	await detail.locator(".devlab-email-tags").scrollIntoViewIfNeeded();
	const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
	check(layout.scroll <= layout.width && layout.dir === "rtl" && layout.theme === "dark", "Tags overflow in Arabic dark mobile mode.");
	await page.screenshot({ path: `../application-email-tags-evidence/${open ? "open" : "local"}-mobile.png` });
	await detail.getByRole("button", { name: `إزالة الوسم ${tag}`, exact: true }).click();
	await detail.getByRole("button", { name: `عرض الرسائل ذات الوسم ${tag}`, exact: true }).waitFor({ state: "detached" });
	if (!open) {
		const viewer = await page.context().browser().newContext();
		try {
			const target = await viewer.newPage();
			await login(target, "tag-viewer", "synthetic-viewer-password");
			await target.goto(origin + workspace);
			await target.getByRole("button", { name: /Tagged synthetic email/ }).click();
			const viewerDetail = target.locator("#project-capture-detail");
			await viewerDetail.getByRole("heading", { name: "Tags", exact: true }).waitFor();
			check(await viewerDetail.getByLabel("New email tag").count() === 0, "Viewer was offered tag editing.");
			check(await viewerDetail.getByRole("button", { name: /^Remove tag/ }).count() === 0, "Viewer was offered tag removal.");
		} finally { await viewer.close(); }
	}
	check(errors.length === 0, "The tag workflow raised a browser exception.");
	return { result: "PASS", mode: open ? "open" : "local-account", checks: ["application capture", "add and persist", "exact filter and clear", "remove", "literal safe rendering", "input limit", "viewer permissions", "Arabic dark mobile"] };
}
