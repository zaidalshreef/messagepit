/* Run only on the disposable local-account workspace at 127.0.0.1:8066. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url());
	check(origin.hostname === "127.0.0.1" && origin.port === "8066", "This fixture requires the disposable workspace.");
	const errors = [];
	page.on("pageerror", (error) => errors.push(error.message));
	await page.setViewportSize({ width: 1280, height: 800 });
	const english = page.getByRole("button", { name: "Switch to English" });
	if (await english.isVisible()) await english.click();
	await page.getByRole("link", { name: "Projects", exact: true }).click();
	await page.getByRole("link", { name: /Other project Open inbox/ }).click();
	await page.getByText("No captured records yet.").waitFor();
	const guide = page.getByRole("button", { name: "View connection guide" });
	check(await guide.isVisible(), "The empty inbox does not offer connection guidance.");
	await guide.focus();
	await page.keyboard.press("Enter");
	const heading = page.getByRole("heading", { name: "Connect an application or CI" });
	await heading.waitFor();
	check(await heading.evaluate((element) => document.activeElement === element), "Focus did not move to connection guidance.");
	check(await page.locator(".devlab-scope-bar bdi").filter({ hasText: "Other project" }).isVisible(), "Connection guidance changed the selected project.");
	await page.getByRole("button", { name: "Captured data", exact: true }).click();
	await page.getByRole("textbox", { name: "Search captured data" }).fill("no-such-message");
	await page.getByRole("button", { name: "Search", exact: true }).click();
	await page.getByText("No matching records.").waitFor();
	check((await guide.count()) === 0, "A search with no matches was presented as an unconnected inbox.");
	await page.getByRole("textbox", { name: "Search captured data" }).fill("");
	await page.getByRole("button", { name: "All", exact: true }).click();
	await page.getByText("Enter a search term to search all channels.").waitFor();
	check((await guide.count()) === 0, "Cross-channel search incorrectly offered connection guidance.");
	await page.getByRole("button", { name: "Email", exact: true }).click();
	await page.getByText("No captured records yet.").waitFor();
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark" });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	const arabicGuide = page.getByRole("button", { name: "عرض دليل الربط" });
	check(await arabicGuide.isVisible(), "The connection shortcut is not localized.");
	await arabicGuide.click();
	const arabicHeading = page.getByRole("heading", { name: "ربط تطبيق أو نظام تكامل مستمر" });
	await arabicHeading.waitFor();
	check(await arabicHeading.evaluate((element) => document.activeElement === element), "Arabic guidance did not receive focus.");
	const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir }));
	check(layout.scroll <= layout.width && layout.dir === "rtl", "Arabic connection guidance overflowed.");
	check(errors.length === 0, `Unexpected browser errors: ${errors.join(", ")}`);
	return { result: "PASS", checks: ["empty inbox guidance", "keyboard focus", "scope retention", "search empty state", "Arabic mobile guidance"] };
}
