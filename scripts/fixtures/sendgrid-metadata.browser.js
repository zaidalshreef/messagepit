/* Run only against disposable local-account 8073/8173 or open 8074/8174 workspaces. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(["http://127.0.0.1:8073", "http://127.0.0.1:8074"].includes(origin), "Use only a disposable workspace.");
	const local = origin.endsWith(":8073");
	const errors = [];
	page.on("pageerror", (error) => errors.push(error.message));
	if (local) {
		await page.context().clearCookies();
		await page.goto(origin + "/auth/login");
		await page.getByLabel("Username").fill("admin");
		await page.getByLabel("Password").fill("synthetic-sendgrid-admin-password");
		await page.getByRole("button", { name: "Sign in" }).click();
		await page.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
	}
	const api = async (method, path, data) => {
		const response = await page.request.fetch(origin + path, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic setup failed (${response.status()}).`);
		return response.json();
	};
	const group = await api("POST", "/api/v1/groups", { name: `SendGrid metadata ${Date.now()}` });
	const project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "Metadata browser" });
	const environment = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
	const headers = {};
	if (local) headers.Authorization = `Bearer ${(await api("POST", `/api/v1/environments/${environment.id}/tokens`, { name: "Synthetic browser", role: "developer", ttl_seconds: 3600 })).secret}`;
	else headers["X-DevLab-Environment"] = environment.id;
	const captureOrigin = `http://127.0.0.1:${local ? 8173 : 8174}`;
	for (const [subject, customArgs] of [
		["Synthetic visible metadata", { scenario: "browser-sendgrid-meta", unsafe: "<img src=x onerror=alert(1)>", arabic: "تجربة" }],
		["Synthetic unavailable metadata", { unusual: "before\u0000after" }],
	]) {
		const response = await page.request.post(captureOrigin + "/v3/mail/send", { headers, data: {
			from: { email: "sender@example.test" }, subject,
			personalizations: [{ to: [{ email: "recipient@example.test" }] }],
			content: [{ type: "text/plain", value: "Synthetic body" }], custom_args: customArgs,
		} });
		check(response.status() === 202, "Synthetic SendGrid capture failed.");
	}
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.goto(origin + `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(environment.id)}`);
	await page.getByRole("button", { name: /Synthetic visible metadata/ }).click();
	const detail = page.locator("#project-capture-detail");
	const metadata = detail.locator(".devlab-capture-metadata");
	await metadata.getByText("browser-sendgrid-meta", { exact: true }).waitFor();
	await metadata.getByText("<img src=x onerror=alert(1)>", { exact: true }).waitFor();
	check(await metadata.locator("img").count() === 0, "Metadata was interpreted as markup.");
	await page.getByRole("button", { name: /Synthetic unavailable metadata/ }).click();
	await metadata.getByText("Some application metadata cannot be shown here. Check the X-SMTPAPI header in the original email.").waitFor();
	check(await metadata.locator("dl").count() === 0, "The warning presented incomplete metadata as complete.");
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark" });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	await metadata.getByText("تعذّر عرض بعض بيانات التطبيق الوصفية هنا. راجع ترويسة X-SMTPAPI في الرسالة الأصلية.").waitFor();
	const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
	check(layout.scroll <= layout.width && layout.dir === "rtl" && layout.theme === "dark", "Arabic metadata warning overflows or uses the wrong theme.");
	await metadata.scrollIntoViewIfNeeded();
	await page.screenshot({ path: `../sendgrid-metadata-evidence/${local ? "local" : "open"}-warning-mobile.png` });
	check(errors.length === 0, `Unexpected browser errors: ${errors.join(", ")}`);
	return { result: "PASS", mode: local ? "local-account" : "open", checks: ["shared metadata", "safe rendering", "unavailable warning", "Arabic mobile dark"] };
}
