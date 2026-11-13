/* Run only on the disposable local-account workspace at 127.0.0.1:8066. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url());
	check(origin.hostname === "127.0.0.1" && origin.port === "8066", "This fixture requires the disposable workspace.");
	const errors = [];
	page.on("pageerror", (error) => errors.push(error.message));
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.goto(origin.origin + "/workspace");
	const english = page.getByRole("button", { name: "Switch to English" });
	if (await english.isVisible()) await english.click();
	await page.getByRole("link", { name: /Batch testing Open inbox/ }).click();
	const list = page.locator(".devlab-capture-list");
	const rows = list.getByRole("button", { name: /Synthetic batch/ });
	await rows.first().waitFor();
	check((await rows.count()) === 3, "The three synthetic messages were not found.");
	for (const address of ["first@example.test", "second@example.test", "third@example.test"]) {
		check((await rows.filter({ hasText: address }).count()) === 1, `Recipient is missing from its inbox row: ${address}`);
	}
	await rows.filter({ hasText: "second@example.test" }).click();
	const detail = page.locator("#project-capture-detail");
	await detail.getByRole("heading", { name: "Synthetic batch" }).waitFor();
	check(await detail.getByText("second@example.test").first().isVisible(), "The selected recipient is incorrect.");
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark" });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
	check(layout.scroll <= layout.width && layout.dir === "rtl" && layout.theme === "dark", "Arabic mobile layout overflowed.");
	check((await rows.filter({ hasText: "إلى:" }).count()) === 3, "Recipient labels are not localized.");
	check((await rows.filter({ hasText: "first@example.test" }).count()) === 1, "Arabic mode lost recipient addresses.");
	check(errors.length === 0, `Unexpected browser errors: ${errors.join(", ")}`);
	return { result: "PASS", checks: ["distinguishable recipients", "selected message", "Arabic dark mobile layout"] };
}
