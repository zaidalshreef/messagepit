/* Run only against the disposable local-account workspace on 127.0.0.1:8068. */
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
	const origin = "http://127.0.0.1:8068";
	check(new URL(page.url()).origin === origin, "Use only the disposable retention workspace.");
	const pageErrors = [];
	page.on("pageerror", (error) => pageErrors.push(error.message));
	await page.context().clearCookies();
	await page.goto(origin + "/auth/login");
	await page.evaluate(() => localStorage.clear());
	const login = async (target, username, password) => {
		await target.goto(origin + "/auth/login");
		await target.getByLabel("Username", { exact: true }).fill(username);
		await target.getByLabel("Password", { exact: true }).fill(password);
		await target.getByRole("button", { name: "Sign in", exact: true }).click();
		await target.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
	};
	await login(page, "admin", "synthetic-retention-admin-password");
	const call = async (method, path, data) => {
		const response = await page.request.fetch(origin + path, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic setup failed (${response.status()}).`);
		const body = await response.text();
		return body ? JSON.parse(body) : null;
	};
	const suffix = Date.now().toString(36);
	const viewerName = `retention-viewer-${suffix}`;
	const group = await call("POST", "/api/v1/groups", { name: `Retention fixture ${suffix}` });
	const projectName = `Retention project ${suffix}`;
	const project = await call("POST", `/api/v1/groups/${group.id}/projects`, { name: projectName });
	const first = (await call("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
	const second = await call("POST", `/api/v1/projects/${project.id}/environments`, { name: "Retention second" });
	await call("POST", "/api/v1/local-users", { username: viewerName, password: "synthetic-retention-viewer-password" });
	await call("POST", `/api/v1/groups/${group.id}/members`, { subject: viewerName });
	await call("POST", `/api/v1/projects/${project.id}/members`, { subject: viewerName, role: "viewer" });
	await call("PUT", `/api/v1/environments/${first.id}/retention`, { max_age_seconds: 7200 });
	await call("PUT", `/api/v1/environments/${second.id}/retention`, { max_age_seconds: 14400 });
	const route = `/settings/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(first.id)}`;
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.emulateMedia({ colorScheme: "light" });
	await page.goto(origin + route);
	await page.locator("#environment-settings > summary").focus();
	await page.keyboard.press("Enter");
	const panel = page.locator("#retention-title").locator("../..");
	await panel.getByRole("heading", { name: "Automatic cleanup" }).waitFor();
	const field = panel.locator("#retention-hours");
	await page.waitForFunction(() => !document.querySelector("#retention-hours").disabled);
	check(await field.inputValue() === "2", "The first scoped setting was not loaded.");
	check(await contrast(panel.getByRole("heading", { name: "Automatic cleanup" })) >= 4.5, "English light heading contrast is insufficient.");
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	await panel.getByRole("heading", { name: "التنظيف التلقائي" }).waitFor();
	check(await page.locator("html").getAttribute("dir") === "rtl", "Arabic direction is missing.");
	check(await panel.evaluate((node) => getComputedStyle(node).direction === "rtl"), "The cleanup panel remained LTR.");
	check(await panel.getByLabel("الاحتفاظ بالسجلات لمدة (بالساعات)").isVisible(), "Arabic input label is missing.");
	const save = panel.getByRole("button", { name: "حفظ مدة الاحتفاظ", exact: true });
	const reload = panel.getByRole("button", { name: "إعادة تحميل إعدادات التنظيف", exact: true });
	let putMode = "normal", failGet = false, putCount = 0, reached, release;
	let gate = Promise.resolve();
	await page.route("**/retention", async (request) => {
		if (request.request().method() === "GET" && failGet) { failGet = false; await request.fulfill({ status: 503, body: "synthetic unavailable" }); }
		else if (request.request().method() === "PUT") {
			putCount++;
			const mode = putMode; putMode = "normal";
			if (mode === "lost") { await request.fetch(); await request.abort("failed"); }
			else if (mode === "unavailable") await request.fulfill({ status: 503, body: "synthetic unavailable" });
			else if (mode === "invalid") await request.fulfill({ status: 400, body: "synthetic invalid" });
			else if (mode === "unexpected-success") { await request.fetch(); await request.fulfill({ status: 200, body: "unexpected response" }); }
			else if (mode === "forbidden") await request.fulfill({ status: 403, body: "synthetic denial" });
			else if (mode === "delay-commit") { reached(); await gate; const response = await request.fetch(); await request.fulfill({ response }); }
			else if (mode === "delay-response") { const response = await request.fetch(); reached(); await gate; await request.fulfill({ response }); }
			else await request.continue();
		} else await request.continue();
	});
	await field.fill("0.5");
	await save.click();
	await panel.getByRole("alert").getByText("أدخل 0 للإيقاف أو مدة من ساعة إلى 8,760 ساعة.").waitFor();
	check(putCount === 0, "An invalid fractional setting was submitted.");
	check(await contrast(panel.getByRole("alert")) >= 4.5, "Arabic light validation contrast is insufficient.");
	await page.getByRole("button", { name: "Switch to English" }).click();
	await panel.getByRole("alert").getByText("Enter 0 to disable or an age from 1 to 8,760 hours.").waitFor();
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	await field.fill("3.25");
	await save.focus();
	await page.keyboard.press("Enter");
	await panel.getByRole("status").getByText("تم حفظ إعدادات التنظيف.").waitFor();
	check((await call("GET", `/api/v1/environments/${first.id}/retention`)).max_age_seconds === 11700, "Fractional hours were not saved correctly.");
	await field.fill("0");
	await save.click();
	await panel.getByRole("status").getByText("تم حفظ إعدادات التنظيف.").waitFor();
	check((await call("GET", `/api/v1/environments/${first.id}/retention`)).max_age_seconds === 0, "Zero did not disable cleanup.");
	putMode = "invalid";
	await field.fill("9");
	await save.click();
	await panel.getByRole("alert").getByText("أدخل 0 للإيقاف أو مدة من ساعة إلى 8,760 ساعة.").waitFor();
	check(await field.inputValue() === "9", "A server validation rejection discarded the draft.");
	putMode = "forbidden";
	await field.fill("10");
	await save.click();
	await panel.getByRole("alert").getByText("تعذّر حفظ إعدادات التنظيف. تحقّق من صلاحيتك وحاول مجددًا.").waitFor();
	check(await field.inputValue() === "10", "A confirmed rejection discarded the draft.");
	putMode = "lost";
	await field.fill("12");
	await save.click();
	await panel.getByRole("alert").getByText("تعذّر تأكيد حفظ إعدادات التنظيف. يظهر الإعداد الحالي؛ راجعه قبل الحفظ مجددًا.").waitFor();
	check(await field.inputValue() === "12", "Lost save was not reloaded.");
	putMode = "unavailable";
	await field.fill("13");
	await save.click();
	await panel.getByRole("alert").getByText("تعذّر تأكيد حفظ إعدادات التنظيف. يظهر الإعداد الحالي؛ راجعه قبل الحفظ مجددًا.").waitFor();
	check(await field.inputValue() === "12", "An uncommitted save was not replaced by the loaded setting.");
	putMode = "lost"; failGet = true;
	await field.fill("15");
	await save.click();
	await panel.getByRole("alert").getByText("تعذّر تأكيد إعداد التنظيف الحالي. أعد تحميله قبل الحفظ مجددًا.").waitFor();
	check(await save.isDisabled() && await field.isDisabled(), "Failed recovery left a stale setting editable.");
	await reload.click();
	await panel.getByRole("alert").getByText("تعذّر تأكيد حفظ إعدادات التنظيف. يظهر الإعداد الحالي؛ راجعه قبل الحفظ مجددًا.").waitFor();
	check(await field.inputValue() === "15" && await save.isEnabled(), "Reload did not restore the scoped setting.");
	putMode = "unexpected-success";
	await field.fill("16");
	await save.click();
	await panel.getByRole("alert").getByText("تعذّر تأكيد حفظ إعدادات التنظيف. يظهر الإعداد الحالي؛ راجعه قبل الحفظ مجددًا.").waitFor();
	check(await field.inputValue() === "16", "An unexpected success response did not reload the setting.");
	failGet = true;
	await page.getByLabel("البيئة", { exact: true }).selectOption(second.id);
	await panel.getByRole("alert").getByText("تعذّر تحميل إعدادات التنظيف.").waitFor();
	check(await field.inputValue() === "" && await save.isDisabled(), "Failed new-environment load exposed an old value.");
	await reload.click();
	await page.waitForFunction(() => !document.querySelector("#retention-hours").disabled);
	check(await field.inputValue() === "4", "New-environment load did not recover.");
	await page.getByLabel("البيئة", { exact: true }).selectOption(first.id);
	await page.waitForFunction(() => !document.querySelector("#retention-hours").disabled);
	let hit = new Promise((resolve) => { reached = resolve; });
	gate = new Promise((resolve) => { release = resolve; });
	putMode = "delay-response";
	await field.fill("22");
	await save.click();
	await hit;
	await page.getByLabel("البيئة", { exact: true }).selectOption(second.id);
	await page.waitForFunction(() => document.querySelector("#retention-hours").value === "4");
	release();
	await page.waitForFunction(() => !document.querySelector("#retention-hours").disabled);
	check(await field.inputValue() === "4" && await panel.getByRole("status").count() === 0, "A delayed save changed the other environment.");
	await page.getByLabel("البيئة", { exact: true }).selectOption(first.id);
	await page.waitForFunction(() => !document.querySelector("#retention-hours").disabled);
	check(await field.inputValue() === "22", "The earlier environment did not reload its saved value.");
	hit = new Promise((resolve) => { reached = resolve; });
	gate = new Promise((resolve) => { release = resolve; });
	putMode = "delay-commit";
	await field.fill("25");
	await save.click();
	await hit;
	await page.getByLabel("البيئة", { exact: true }).selectOption(second.id);
	await page.waitForFunction(() => document.querySelector("#retention-hours").value === "4");
	await page.getByLabel("البيئة", { exact: true }).selectOption(first.id);
	await page.waitForFunction(() => document.querySelector("#retention-hours").value === "22");
	release();
	await panel.getByRole("alert").getByText("كان هناك حفظ معلّق أثناء تغيير البيئة. يظهر الإعداد الحالي؛ راجعه قبل الحفظ مجددًا.").waitFor();
	check(await field.inputValue() === "25" && await save.isEnabled(), "A late save was not reloaded after switching back.");
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark" });
	await page.waitForFunction(() => document.documentElement.getAttribute("data-bs-theme") === "dark");
	await page.waitForTimeout(250);
	check(await contrast(panel.getByRole("heading", { name: "التنظيف التلقائي" })) >= 4.5, "Arabic dark heading contrast is insufficient.");
	check(await contrast(save) >= 4.5, "Arabic dark action contrast is insufficient.");
	check(await contrast(panel.getByRole("alert")) >= 4.5, "Arabic dark error contrast is insufficient.");
	await save.click();
	await panel.getByRole("status").waitFor();
	check(await contrast(panel.getByRole("status")) >= 4.5, "Arabic dark success contrast is insufficient.");
	const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir }));
	check(layout.scroll <= layout.width && layout.dir === "rtl", "Arabic cleanup settings overflow at a narrow width.");
	await page.unroute("**/retention");
	const viewerContext = await page.context().browser().newContext();
	try {
		const viewer = await viewerContext.newPage();
		await login(viewer, viewerName, "synthetic-retention-viewer-password");
		await viewer.goto(origin + route);
		await viewer.getByRole("heading", { name: projectName }).waitFor();
		check(await viewer.locator("#environment-settings").count() === 0, "A viewer saw cleanup administration.");
		const denied = await viewer.request.put(origin + `/api/v1/environments/${first.id}/retention`, { data: { max_age_seconds: 3600 }, headers: { Origin: origin } });
		check(denied.status() === 403 || denied.status() === 404, "A viewer could change cleanup settings.");
	} finally { await viewerContext.close(); }
	check(pageErrors.length === 0, `Unexpected browser errors: ${pageErrors.join(", ")}`);
	return { result: "PASS", checks: ["Arabic/English and keyboard", "validation, fractional hours and disable", "rejected and uncertain save recovery", "load failure and retry", "in-flight environment switches", "RTL dark narrow layout", "viewer denial"] };
}
