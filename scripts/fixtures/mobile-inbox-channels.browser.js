/* Run against an isolated open workspace with synthetic SMS and webhook captures. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url());
	check(origin.hostname === "127.0.0.1", "This test requires a loopback application.");
	await page.setViewportSize({ width: 390, height: 844 });
	await page.goto(origin.origin + "/projects");
	const english = page.getByRole("button", { name: "Switch to English" });
	if (await english.isVisible()) await english.click();
	const list = page.locator("#project-capture-list");
	const detail = page.locator("#project-capture-detail");
	await page.getByRole("button", { name: "SMS", exact: true }).click();
	const sms = page.getByRole("button", { name: /Synthetic mobile SMS inspection/ });
	await page.route("**/sms/*", (route) => route.fulfill({ status: 500, body: "synthetic failure" }));
	await sms.click();
	await page.getByRole("alert").getByText("Unable to load this record.").waitFor();
	check(await list.isVisible() && !(await detail.isVisible()), "An error hid the mobile capture list.");
	await page.unroute("**/sms/*");
	await sms.click();
	await detail.getByText("Synthetic mobile SMS inspection").waitFor();
	check(!(await list.isVisible()) && await detail.isVisible(), "SMS detail did not replace the mobile list.");
	await detail.getByRole("button", { name: "Back to captures" }).click();
	check(await sms.evaluate((element) => document.activeElement === element), "Returning from SMS did not restore focus.");
	await page.getByRole("button", { name: "Webhooks", exact: true }).click();
	const webhook = page.getByRole("button", { name: /POST \/synthetic\/mobile/ });
	await webhook.click();
	await detail.getByText(/synthetic mobile webhook inspection/).waitFor();
	check(!(await list.isVisible()) && await detail.isVisible(), "Webhook detail did not replace the mobile list.");
	await detail.getByRole("button", { name: "Back to captures" }).click();
	check(await webhook.evaluate((element) => document.activeElement === element), "Returning from webhook did not restore focus.");
	return { result: "PASS", checks: ["SMS detail", "load-error recovery", "webhook detail", "focus restoration"] };
}
