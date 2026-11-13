/* Run only against disposable workspaces on 8063/1863 (open) or 8064/1864 (local). */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(["http://127.0.0.1:8063", "http://127.0.0.1:8064"].includes(origin), "Use only a disposable MIM SMS workspace.");
	const open = origin.endsWith(":8063");
	const errors = [];
	page.on("pageerror", (error) => errors.push(error.message));
	if (!open) {
		await page.goto(origin + "/auth/login");
		const english = page.getByRole("button", { name: "Switch to English" });
		if (await english.isVisible()) await english.click();
		await page.getByLabel("Username").fill("admin");
		await page.getByLabel("Password").fill("synthetic-guide-admin-password");
		await page.getByRole("button", { name: "Sign in", exact: true }).click();
		await page.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
	}
	const api = async (method, path, data) => {
		const response = await page.request.fetch(origin + path, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic setup failed (${response.status()}).`);
		return response.json();
	};
	const group = await api("POST", "/api/v1/groups", { name: `MIM SMS ${Date.now()}` });
	const project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "Synthetic MIM client" });
	const environment = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
	const headers = { "Content-Type": "application/json" };
	if (open) headers["X-DevLab-Environment"] = environment.id;
	else headers["X-API-Key"] = (await api("POST", `/api/v1/environments/${environment.id}/tokens`, { name: "synthetic browser", role: "developer", ttl_seconds: 3600 })).secret;
	const body = `Synthetic MIM message ${Date.now()}`;
	const response = await page.request.post(`http://127.0.0.1:${open ? 1863 : 1864}/msgs/mim`, { headers, data: { msg: body, numbers: "+15550000001", username: "synthetic-user" } });
	check(response.status() === 202, "Synthetic MIM SMS was not captured.");
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.emulateMedia({ colorScheme: "light" });
	await page.goto(origin + `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(environment.id)}`);
	const english = page.getByRole("button", { name: "Switch to English" });
	if (await english.isVisible()) await english.click();
	await page.getByRole("button", { name: "API mocks", exact: true }).click();
	await page.getByRole("link", { name: "Connection details", exact: true }).click();
	const guide = page.locator("#integration .devlab-connection-guide");
	await guide.getByRole("heading", { name: "SMS (MIM applications)", exact: true }).waitFor();
	const mimGuide = guide.locator("details").filter({ has: page.getByText("MIM SMS setup", { exact: true }) });
	await mimGuide.getByText("MIM SMS setup", { exact: true }).click();
	check(await mimGuide.getByText(/rebuild the Laravel configuration cache if used/).isVisible(), "Laravel configuration cache guidance is missing.");
	check(await mimGuide.getByText("SMS_DRIVER=mim", { exact: true }).isVisible(), "MIM driver guidance is missing.");
	check(await mimGuide.getByText("SMS_BASE_URL=<listener-url>/msgs/mim", { exact: true }).isVisible(), "MIM endpoint guidance is missing.");
	check(await mimGuide.getByText(open ? "SMS_TOKEN=<optional test value>" : "SMS_TOKEN=<developer credential>", { exact: true }).isVisible(), "MIM credential guidance is missing.");
	check(await mimGuide.getByText(/without sending SMS/).isVisible(), "Capture-only behavior is not explained.");
	if (open) check(await mimGuide.getByText("MP_OPEN_CAPTURE_ENVIRONMENT", { exact: true }).isVisible(), "Default environment guidance is missing.");
	else check(await mimGuide.getByText(/client sends it in X-API-Key/).isVisible(), "API key header guidance is missing.");
	await page.getByRole("link", { name: "Inbox", exact: true }).click();
	await page.getByRole("button", { name: "SMS", exact: true }).click();
	await page.getByRole("button", { name: new RegExp(body) }).click();
	const detail = page.locator("#project-capture-detail");
	await detail.getByText("Sender not supplied", { exact: false }).waitFor();
	check(await detail.getByText(body, { exact: true }).isVisible(), "The captured message body is missing.");
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark" });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	check(await detail.getByText("لم يُقدَّم المرسل", { exact: false }).isVisible(), "Missing sender is not translated.");
	const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
	check(layout.scroll <= layout.width && layout.dir === "rtl" && layout.theme === "dark", "MIM SMS detail overflows in Arabic dark mode.");
	await detail.scrollIntoViewIfNeeded();
	await page.screenshot({ path: `../mim-sms-client-evidence/${open ? "open" : "auth"}-mobile.png` });
	await page.goto(origin + `/settings/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(environment.id)}#integration`);
	await guide.getByText("إعداد الرسائل النصية لتطبيقات الوزارة", { exact: true }).waitFor();
	check(await guide.evaluate((node) => getComputedStyle(node).direction) === "rtl", "Arabic setup guide is not right to left.");
	check(errors.length === 0, "MIM SMS workspace raised a browser exception.");
	return { result: "PASS", mode: open ? "open" : "local-account", checks: ["MIM runtime guide", "capture without sender", "Arabic dark mobile"] };
}
