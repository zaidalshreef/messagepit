/* Run only against the disposable local-account workspace on 127.0.0.1:8067. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const contrast = (target) => target.evaluate((element) => {
		const components = (color) => color.match(/[\d.]+/g)?.map(Number) || [];
		const luminance = (values) => {
			const linear = values.slice(0, 3).map((value) => { const c = value / 255; return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4; });
			return 0.2126 * linear[0] + 0.7152 * linear[1] + 0.0722 * linear[2];
		};
		const fg = components(getComputedStyle(element).color);
		let node = element, bg = [];
		while (node) {
			bg = components(getComputedStyle(node).backgroundColor);
			if (bg.length >= 3 && (bg.length < 4 || bg[3] > 0.99)) break;
			node = node.parentElement;
		}
		if (!node || fg.length < 3) return 0;
		const a = luminance(fg), b = luminance(bg);
		return (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05);
	});
	const origin = "http://127.0.0.1:8067";
	check(new URL(page.url()).origin === origin, "Use only the disposable credentials workspace.");
	const errors = [];
	page.on("pageerror", (error) => errors.push(error.message));
	await page.context().clearCookies();
	await page.addInitScript(() => { window.confirm = (message) => { window.__credentialConfirmation = message; return true; }; });
	await page.goto(origin + "/auth/login");
	await page.evaluate(() => localStorage.clear());
	const login = async (target, username, password) => {
		await target.goto(origin + "/auth/login");
		await target.getByLabel("Username", { exact: true }).fill(username);
		await target.getByLabel("Password", { exact: true }).fill(password);
		await target.getByRole("button", { name: "Sign in", exact: true }).click();
		await target.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
	};
	await login(page, "admin", "synthetic-credentials-admin-password");
	const call = async (method, path, data) => {
		const response = await page.request.fetch(origin + path, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic setup failed (${response.status()}).`);
		const body = await response.text();
		return body ? JSON.parse(body) : null;
	};
	const suffix = Date.now().toString(36);
	const viewerName = `credential-viewer-${suffix}`;
	const projectName = `Credential project ${suffix}`;
	await call("POST", "/api/v1/local-users", { username: viewerName, password: "synthetic-credential-viewer-password" });
	const group = await call("POST", "/api/v1/groups", { name: `Credential fixture ${suffix}` });
	await call("POST", `/api/v1/groups/${group.id}/members`, { subject: viewerName });
	const project = await call("POST", `/api/v1/groups/${group.id}/projects`, { name: projectName });
	await call("POST", `/api/v1/projects/${project.id}/members`, { subject: viewerName, role: "viewer" });
	const first = (await call("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
	const second = await call("POST", `/api/v1/projects/${project.id}/environments`, { name: "Credential second" });
	const path = `/settings/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(first.id)}`;
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.emulateMedia({ colorScheme: "light" });
	await page.goto(origin + path);
	await page.locator("#environment-settings > summary").focus();
	await page.keyboard.press("Enter");
	await page.locator("#environment-settings[open]").waitFor();
	const panel = page.locator("#credentials-title").locator("../..");
	await panel.getByRole("heading", { name: "Service credentials", exact: true }).waitFor();
	check(await contrast(panel.getByRole("heading", { name: "Service credentials", exact: true })) >= 4.5, "English light heading contrast is insufficient.");
	check(await panel.getByLabel("Credential name").isVisible(), "English credential controls are missing.");
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	await panel.getByRole("heading", { name: "بيانات اعتماد الخدمة", exact: true }).waitFor();
	check(await page.locator("html").getAttribute("dir") === "rtl", "Arabic direction is missing.");
	check(await panel.getAttribute("lang") !== "en" && await panel.evaluate((node) => getComputedStyle(node).direction) === "rtl", "Credential settings remained English/LTR.");
	check(await page.getByText("إعداد التنظيف التلقائي متاح باللغة الإنجليزية.").isVisible(), "The remaining English-only cleanup panel is not identified.");
	const cleanup = page.locator("#retention-title").locator("../..");
	check(await cleanup.evaluate((node) => node.closest('[lang="en"][dir="ltr"]') !== null), "The untranslated cleanup panel lost its language marker.");
	const longName = "synthetic-" + "x".repeat(80);
	await panel.getByLabel("اسم بيانات الاعتماد", { exact: true }).fill(longName);
	await panel.getByLabel("الدور", { exact: true }).selectOption("viewer");
	await panel.getByLabel("مدة الصلاحية (بالدقائق)").fill("60");
	let failIssue = true;
	await page.route("**/tokens", async (route) => {
		if (failIssue && route.request().method() === "POST") { failIssue = false; await route.fulfill({ status: 400, body: "synthetic rejection" }); }
		else await route.continue();
	});
	await panel.getByRole("button", { name: "إصدار بيانات الاعتماد", exact: true }).focus();
	await page.keyboard.press("Enter");
	await panel.getByRole("alert").getByText("تعذّر إصدار بيانات الاعتماد. تحقّق من الاسم ومدة الصلاحية.").waitFor();
	await page.getByRole("button", { name: "Switch to English" }).click();
	await panel.getByRole("alert").getByText("Unable to issue the credential. Check the name and lifetime.").waitFor();
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	await page.unroute("**/tokens");
	await panel.getByRole("button", { name: "إصدار بيانات الاعتماد", exact: true }).click();
	const secret = panel.getByLabel("بيانات اعتماد الخدمة الجديدة", { exact: true });
	await secret.waitFor();
	check((await secret.inputValue()).length > 20 && await secret.getAttribute("dir") === "ltr", "The one-time credential was not displayed LTR.");
	check(await panel.getByText("انسخ بيانات الاعتماد الآن.").isVisible(), "One-time credential guidance was not translated.");
	await panel.locator("li").filter({ hasText: longName }).getByText("مشاهد", { exact: false }).waitFor();
	const item = panel.locator("li").filter({ hasText: longName });
	check(await item.locator("bdi[dir=auto]").count() > 0 && await item.getByText("تنتهي الصلاحية في", { exact: false }).isVisible(), "Credential name or expiration is not localized and isolated.");
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark" });
	await page.waitForFunction(() => document.documentElement.getAttribute("data-bs-theme") === "dark");
	await page.waitForTimeout(250); // Let theme transitions settle before measuring contrast.
	check(await contrast(panel.getByRole("heading", { name: "بيانات اعتماد الخدمة", exact: true })) >= 4.5, "Arabic dark heading contrast is insufficient.");
	check(await contrast(panel.getByRole("button", { name: "إصدار بيانات الاعتماد", exact: true })) >= 4.5, "Arabic dark action contrast is insufficient.");
	const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir }));
	check(layout.scroll <= layout.width && layout.dir === "rtl", "Arabic credential settings overflow at a narrow width.");
	let failLoad = true;
	await page.route("**/tokens", async (route) => {
		if (failLoad && route.request().method() === "GET") { failLoad = false; await route.fulfill({ status: 503, body: "synthetic unavailable" }); }
		else await route.continue();
	});
	await page.getByLabel("البيئة", { exact: true }).selectOption(second.id);
	await panel.getByRole("alert").getByText("تعذّر تحميل بيانات الاعتماد.").waitFor();
	check(await secret.count() === 0, "Changing environments exposed the earlier one-time credential.");
	await page.unroute("**/tokens");
	await page.getByLabel("البيئة", { exact: true }).selectOption(first.id);
	await panel.locator("li").filter({ hasText: longName }).waitFor();
	await page.getByLabel("البيئة", { exact: true }).selectOption(second.id);
	await panel.getByText("لا توجد بيانات اعتماد لهذه البيئة.").waitFor();
	await page.getByLabel("البيئة", { exact: true }).selectOption(first.id);
	await panel.locator("li").filter({ hasText: longName }).waitFor();
	check(await secret.count() === 0, "Returning to the environment restored the secret.");
	let failRevoke = true;
	await page.route("**/tokens/*", async (route) => {
		if (failRevoke && route.request().method() === "DELETE") { failRevoke = false; await route.fulfill({ status: 400, body: "synthetic rejection" }); }
		else await route.continue();
	});
	await panel.getByRole("button", { name: `إلغاء بيانات اعتماد ${longName}` }).click();
	await panel.getByRole("alert").getByText("تعذّر إلغاء بيانات الاعتماد.").waitFor();
	await page.unroute("**/tokens/*");
	await panel.getByRole("button", { name: `إلغاء بيانات اعتماد ${longName}` }).click();
	await panel.locator("li").filter({ hasText: longName }).getByText("أُلغيَت", { exact: false }).waitFor();
	const confirmation = await page.evaluate(() => window.__credentialConfirmation);
	check(confirmation.includes("هل تريد إلغاء بيانات الاعتماد") && confirmation.includes(longName), "The revoke confirmation was not localized.");
	await page.getByRole("button", { name: "Switch to English" }).click();
	await panel.getByRole("heading", { name: "Service credentials" }).waitFor();
	check(await panel.locator("li").filter({ hasText: longName }).getByText("Revoked", { exact: false }).isVisible(), "Revoked status did not switch back to English.");
	const viewerContext = await page.context().browser().newContext();
	try {
		const viewer = await viewerContext.newPage();
		await login(viewer, viewerName, "synthetic-credential-viewer-password");
		await viewer.goto(origin + path);
		await viewer.getByRole("heading", { name: projectName }).waitFor();
		check(await viewer.locator("#environment-settings").count() === 0, "A viewer saw credential administration.");
		const denied = await viewer.request.get(origin + `/api/v1/environments/${first.id}/tokens`);
		check(denied.status() === 403 || denied.status() === 404, "A viewer could list service credentials.");
	} finally { await viewerContext.close(); }
	check(errors.length === 0, `Unexpected browser errors: ${errors.join(", ")}`);
	return { result: "PASS", checks: ["English/Arabic controls and errors", "issue and one-time secret", "load/revoke failures and recovery", "environment isolation", "revocation", "RTL dark narrow layout", "viewer denial"] };
}
