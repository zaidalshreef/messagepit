/* Run against a fresh synthetic open workspace seeded with scoped-html-preview-seed.py. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url());
	check(origin.hostname === "127.0.0.1", "This test requires a loopback application.");
	const errors = [];
	page.on("pageerror", (error) => errors.push(error.message));
	await page.setViewportSize({ width: 1280, height: 720 });
	await page.goto(origin.origin + "/projects");
	const english = page.getByRole("button", { name: "Switch to English" });
	if (await english.isVisible()) await english.click();
	const first = page.locator(".devlab-capture-list button").first();
	await first.waitFor();
	const scope = page.locator(".devlab-scope-bar");
	const change = scope.getByRole("button", { name: "Change", exact: true });
	check(await change.isVisible(), "The selected context cannot be changed on desktop.");
	check(!(await page.locator("#inbox-group").isVisible()), "Context selectors should start collapsed.");
	check((await first.boundingBox()).y < 620, "The message list starts too far down the desktop viewport.");
	await change.focus();
	await page.keyboard.press("Enter");
	check(await page.getByLabel("Group", { exact: true }).isVisible(), "Group selector did not open.");
	check(await page.getByLabel("Project", { exact: true }).isVisible(), "Project selector did not open.");
	check(await page.getByLabel("Environment", { exact: true }).isVisible(), "Environment selector did not open.");
	await scope.getByRole("button", { name: "Done", exact: true }).click();
	check(!(await page.locator("#inbox-group").isVisible()), "Context selectors did not close.");
	check(await first.getByText("sender@example.test").isVisible(), "Email sender is missing from the list.");
	const multipleRecipients = page.getByRole("button", { name: /Synthetic delivery details/ });
	check(await multipleRecipients.getByText(/layla@example.test, qa2@example.test/).isVisible(), "Multiple recipients are missing from the list.");
	const missingRecipient = page.getByRole("button", { name: /Missing recipient headers/ });
	check((await missingRecipient.locator(".devlab-capture-recipient").count()) === 0, "A missing recipient was fabricated.");
	const longSnippet = page.getByRole("button", { name: /Large HTML message/ }).locator(".devlab-capture-snippet");
	check((await longSnippet.evaluate((el) => getComputedStyle(el).webkitLineClamp)) === "2", "Long previews are not limited.");
	await page.getByRole("button", { name: /HTML-only message/ }).click();
	const detail = page.locator("#project-capture-detail");
	await detail.getByRole("heading", { name: "HTML-only message" }).waitFor();
	await page.getByRole("button", { name: "Integration", exact: true }).click();
	await page.getByRole("heading", { name: "Connect an application or CI" }).waitFor();
	await page.getByRole("button", { name: "Captured data", exact: true }).click();
	check(await detail.getByRole("heading", { name: "HTML-only message" }).isVisible(), "Switching views lost the selected message.");
	await page.setViewportSize({ width: 390, height: 844 });
	await page.goto(origin.origin + "/projects");
	await first.waitFor();
	const mobileFirst = await first.boundingBox();
	check(mobileFirst.y + mobileFirst.height <= 844, "The first message does not fit in the mobile viewport.");
	const mobileChannels = page.getByRole("group", { name: "Message type" });
	for (const name of ["All", "Test run", "Email", "SMS", "Webhooks"]) {
		check(await mobileChannels.getByRole("button", { name, exact: true }).isVisible(), `Mobile channel is missing: ${name}`);
	}
	const webhookLines = await mobileChannels.getByRole("button", { name: "Webhooks", exact: true }).evaluate((element) => {
		const range = document.createRange();
		range.selectNodeContents(element);
		return Array.from(range.getClientRects()).filter((rect) => rect.width > 0).length;
	});
	check(webhookLines === 1, "The Webhooks label breaks across lines on mobile.");
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark" });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	const dimensions = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
	check(dimensions.scroll <= dimensions.width && dimensions.dir === "rtl" && dimensions.theme === "dark", "Arabic mobile dark layout overflowed.");
	check(await page.locator(".devlab-scope-bar").getByRole("button", { name: "تغيير" }).isVisible(), "Arabic context control is missing.");
	const rtlChannelsFit = await page.locator(".devlab-channel-tabs button").evaluateAll((buttons) => buttons.every((button) => button.scrollWidth <= button.clientWidth));
	check(rtlChannelsFit, "An Arabic channel label overflows its button.");
	check(errors.length === 0, `Unexpected browser errors: ${errors.join(", ")}`);
	return { result: "PASS", checks: ["desktop context", "keyboard selectors", "sender and bounded snippets", "selection retained", "mobile first viewport", "Arabic dark layout"] };
}
