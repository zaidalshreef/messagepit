/* Run against a fresh synthetic open workspace seeded with scoped-html-preview-seed.py. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url());
	check(origin.hostname === "127.0.0.1", "This test requires a loopback application.");
	const pageErrors = [];
	page.on("pageerror", (error) => pageErrors.push(error.message));
	await page.setViewportSize({ width: 1440, height: 1000 });
	await page.emulateMedia({ colorScheme: "light" });
	await page.goto(origin.origin + "/projects");
	const english = page.getByRole("button", { name: "Switch to English" });
	if (await english.isVisible()) await english.click();
	await page.getByRole("button", { name: /HTML-only message/ }).click();
	const detail = page.locator("#project-capture-detail");
	await detail.getByRole("heading", { name: "HTML-only message" }).waitFor();
	const views = detail.getByRole("group", { name: "Email view" });
	check((await views.count()) === 1, "Email views are not in one labeled group.");
	const button = (name) => views.getByRole("button", { name, exact: true });
	for (const name of ["Preview", "Plain text", "HTML source", "Headers", "Web addresses", "HTML check"]) {
		check(await button(name).isVisible(), `Missing email view: ${name}`);
	}
	check((await button("Preview").getAttribute("aria-pressed")) === "true", "Preview is not selected by default.");
	await page.frameLocator('iframe[title="Email preview"]').getByRole("heading", { name: "HTML-only marker" }).waitFor();
	await detail.getByRole("button", { name: "Phone 375 px" }).click();
	let release;
	let started;
	let settled;
	const gate = new Promise((resolve) => { release = resolve; });
	const requestStarted = new Promise((resolve) => { started = resolve; });
	const requestSettled = new Promise((resolve) => { settled = resolve; });
	await page.route("**/headers", async (route) => { started(); await gate; try { await route.fulfill({ json: { "X-Stale": ["old result"] } }); } catch { /* The browser canceled the request. */ } finally { settled(); } });
	await button("Headers").click();
	await requestStarted;
	check(await detail.getByText("Loading headers…").isVisible(), "The loading state is missing.");
	await button("Plain text").click();
	release();
	await requestSettled;
	check((await button("Plain text").getAttribute("aria-pressed")) === "true", "A slow inspection blocked the selected view.");
	check((await detail.getByText("old result").count()) === 0, "A canceled inspection appeared in another view.");
	await page.unroute("**/headers");
	await button("Headers").click();
	await detail.getByRole("region", { name: "Email headers" }).waitFor();
	check((await button("Headers").getAttribute("aria-pressed")) === "true", "Headers are not selected.");
	check((await detail.locator('iframe[title="Email preview"]').count()) === 0, "Preview stayed active under headers.");
	await button("HTML check").click();
	await detail.getByRole("region", { name: "HTML compatibility" }).waitFor();
	check((await detail.getByRole("region", { name: "Email headers" }).count()) === 0, "A previous report remained visible.");
	await button("Preview").click();
	await page.frameLocator('iframe[title="Email preview"]').getByRole("heading", { name: "HTML-only marker" }).waitFor();
	check((await detail.getByRole("button", { name: "Phone 375 px" }).getAttribute("aria-pressed")) === "true", "Preview width was lost while inspecting.");
	await button("Plain text").click();
	check(await detail.getByText(/This text was generated from HTML/).isVisible(), "Generated text is not identified.");
	await button("HTML source").click();
	check((await detail.locator("pre").textContent()).includes("<html>"), "HTML source is unavailable.");
	await page.getByRole("button", { name: /Plain text fixture/ }).click();
	await detail.getByRole("heading", { name: "Plain text fixture" }).waitFor();
	check((await button("Plain text").getAttribute("aria-pressed")) === "true", "Plain-only email did not select text.");
	check((await button("Preview").count()) === 0 && (await button("HTML check").count()) === 0, "Plain-only email offers HTML views.");
	await button("Headers").click();
	await detail.getByRole("region", { name: "Email headers" }).waitFor();
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark" });
	await detail.getByRole("button", { name: "Back to captures" }).click();
	await page.getByRole("button", { name: /HTML-only message/ }).click();
	await detail.getByRole("heading", { name: "HTML-only message" }).waitFor();
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
	check(layout.scroll <= layout.width && layout.dir === "rtl" && layout.theme === "dark", "Mobile Arabic dark layout failed.");
	const arabicViews = detail.getByRole("group", { name: "عرض البريد الإلكتروني" });
	check(await arabicViews.getByRole("button", { name: "الترويسات", exact: true }).isVisible(), "Headers view is not localized.");
	check(await arabicViews.getByRole("button", { name: "فحص HTML", exact: true }).isVisible(), "HTML check is not localized.");
	check(pageErrors.length === 0, `Unexpected browser errors: ${pageErrors.join(", ")}`);
	return { result: "PASS", checks: ["one view switcher", "default preview", "cancel slow inspection", "direct inspection changes", "width retention", "text and source", "plain-only email", "mobile Arabic dark"] };
}
