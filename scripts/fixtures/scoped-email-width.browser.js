/* Run with playwright-cli against a fresh, seeded synthetic open workspace. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => {
		if (!condition) throw new Error(message);
	};
	const origin = new URL(page.url());
	check(origin.hostname === "127.0.0.1", "This test requires a loopback application.");
	await page.setViewportSize({ width: 1600, height: 1000 });
	await page.goto(origin.origin + "/projects");
	await page.getByRole("button", { name: /Synthetic security preview/ }).click();
	const frame = page.frameLocator('iframe[title="Email preview"]');
	await frame.getByRole("heading", { name: "Visual preview marker" }).waitFor();
	const controls = page.getByRole("group", { name: "Preview width" });
	const fit = controls.getByRole("button", { name: "Fit", exact: true });
	const tablet = controls.getByRole("button", { name: "Tablet 768 px", exact: true });
	const phone = controls.getByRole("button", { name: "Phone 375 px", exact: true });
	check((await fit.getAttribute("aria-pressed")) === "true", "Fit should be the initial width.");
	await tablet.click();
	check((await tablet.getAttribute("aria-pressed")) === "true", "Tablet was not selected.");
	check((await frame.locator("body").evaluate(() => innerWidth)) === 768, "Tablet viewport is not 768 px.");
	check(!(await frame.locator("body").evaluate(() => matchMedia("(max-width: 500px)").matches)), "Tablet media query is incorrect.");
	await phone.focus();
	await page.keyboard.press("Enter");
	await page.waitForFunction(() => document.querySelector(".devlab-email-preview--phone")?.getBoundingClientRect().width === 377);
	check((await frame.locator("body").evaluate(() => innerWidth)) === 375, "Phone viewport is not 375 px.");
	check(await frame.locator("body").evaluate(() => matchMedia("(max-width: 500px)").matches), "Phone media query is incorrect.");
	check((await frame.locator("body").evaluate(() => window.origin)) === "null", "Preview isolation changed.");
	await page.getByRole("button", { name: "Plain text", exact: true }).click();
	check((await controls.count()) === 0, "Width controls should appear only for the HTML preview.");
	await page.getByRole("button", { name: "Preview", exact: true }).click();
	check((await phone.getAttribute("aria-pressed")) === "true", "Preview width was lost when changing views.");
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark" });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	const layout = await page.evaluate(() => ({
		width: document.documentElement.clientWidth,
		scrollWidth: document.documentElement.scrollWidth,
		direction: document.documentElement.dir,
		theme: document.documentElement.getAttribute("data-bs-theme"),
	}));
	check(layout.scrollWidth <= layout.width, "The preview caused page-level horizontal overflow.");
	check(layout.direction === "rtl" && layout.theme === "dark", "Arabic dark layout was not active.");
	const stage = page.getByRole("region", { name: "منطقة معاينة البريد الإلكتروني" });
	check(await stage.evaluate((element) => element.scrollWidth > element.clientWidth), "Narrow preview cannot scroll.");
	check((await page.getByRole("button", { name: /الهاتف/ }).getAttribute("aria-pressed")) === "true", "Arabic width state was lost.");
	return { result: "PASS", checks: ["fit, tablet and phone widths", "sandbox", "view state", "mobile RTL dark"] };
}
