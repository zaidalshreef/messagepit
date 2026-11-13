/* Run against a fresh synthetic open workspace seeded with scoped-html-preview-seed.py. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url());
	check(origin.hostname === "127.0.0.1", "This test requires a loopback application.");
	const errors = [];
	page.on("pageerror", (error) => errors.push(error.message));
	await page.setViewportSize({ width: 1280, height: 800 });
	await page.goto(origin.origin + "/projects");
	const english = page.getByRole("button", { name: "Switch to English" });
	if (await english.isVisible()) await english.click();
	const list = page.locator("#project-capture-list");
	const detail = page.locator("#project-capture-detail");
	const record = page.getByRole("button", { name: /HTML-only message/ });
	await record.click();
	const heading = detail.getByRole("heading", { name: "HTML-only message" });
	await heading.waitFor();
	const desktopHeading = await heading.boundingBox();
	check(desktopHeading.y >= 72 && desktopHeading.y + desktopHeading.height <= 800, "A message selected near the end of a long list opened outside the desktop viewport.");
	await page.setViewportSize({ width: 390, height: 844 });
	await page.goto(origin.origin + "/projects");
	await record.click();
	await heading.waitFor();
	check(!(await list.isVisible()), "The mobile list remains visible while inspecting a message.");
	check(await detail.isVisible(), "The selected message is not visible on mobile.");
	check(await detail.evaluate((element) => document.activeElement === element), "Mobile focus did not move to the selected message.");
	const back = detail.getByRole("button", { name: "Back to captures" });
	await back.focus();
	await page.keyboard.press("Enter");
	check(await list.isVisible(), "Returning to captures did not reveal the list.");
	check(!(await detail.isVisible()), "The message remains visible after returning to the mobile list.");
	check(await record.evaluate((element) => document.activeElement === element), "Focus did not return to the selected capture.");
	await record.click();
	await detail.getByRole("heading", { name: "HTML-only message" }).waitFor();
	await page.setViewportSize({ width: 1280, height: 800 });
	check(await list.isVisible() && await detail.isVisible(), "Desktop must retain the list and message side by side.");
	check(!(await back.isVisible()), "The mobile back control appears on desktop.");
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark" });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	check(!(await list.isVisible()) && await detail.isVisible(), "Arabic mobile did not preserve the selected message.");
	const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
	check(layout.scroll <= layout.width && layout.dir === "rtl" && layout.theme === "dark", "Arabic dark mobile layout overflowed.");
	const arabicBack = detail.getByRole("button", { name: "العودة إلى السجلات" });
	const contrast = await arabicBack.evaluate((element) => {
		const color = (value) => value.match(/\d+/g).slice(0, 3).map(Number);
		const luminance = (rgb) => rgb.map((n) => n / 255).map((v) => v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4).reduce((sum, value, i) => sum + value * [0.2126, 0.7152, 0.0722][i], 0);
		const foreground = luminance(color(getComputedStyle(element).color));
		const background = luminance(color(getComputedStyle(element.closest(".devlab-inbox")).backgroundColor));
		return (Math.max(foreground, background) + 0.05) / (Math.min(foreground, background) + 0.05);
	});
	check(contrast >= 4.5, "The mobile back control has insufficient dark-mode contrast.");
	await arabicBack.click();
	check(await list.isVisible() && !(await detail.isVisible()), "Arabic back control did not return to the list.");
	check(errors.length === 0, `Unexpected browser errors: ${errors.join(", ")}`);
	return { result: "PASS", checks: ["long desktop list", "mobile list and detail", "keyboard focus restoration", "desktop split", "Arabic dark mobile contrast"] };
}
