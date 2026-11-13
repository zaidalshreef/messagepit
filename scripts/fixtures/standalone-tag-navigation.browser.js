/* Run only against the disposable standalone workspace on 8079/8179. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(origin === "http://127.0.0.1:8079", "Use only the disposable standalone workspace.");
	const errors = [];
	page.on("pageerror", (error) => errors.push(error.message));
	page.on("console", (message) => { if (message.type() === "error" && /regular expression|SyntaxError/i.test(message.text())) errors.push(message.text()); });
	const tag = "qa[foo(test / <literal>";
	const sent = await page.request.post("http://127.0.0.1:8179/email", {
		data: { From: "sender@example.test", To: "recipient@example.test", Subject: "Standalone application tag", TextBody: "Synthetic body", Tag: tag },
	});
	check(sent.status() === 200, "Synthetic tagged email was not captured.");
	const search = await page.request.get(origin + "/api/v1/search?query=synthetic");
	check(search.ok() && (await search.json()).tags.includes(tag), "The standalone tag list did not retain the literal name.");
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.goto(origin + "/search?q=synthetic");
	await page.waitForTimeout(2000);
	check(errors.length === 0, "A literal application tag crashed standalone navigation.");
	await page.getByText("Standalone application tag", { exact: true }).first().waitFor();
	const tagLink = page.locator(".devlab-mail-sidebar a").filter({ hasText: tag });
	await tagLink.waitFor({ timeout: 5000 });
	check(errors.length === 0, "A literal application tag crashed standalone navigation.");
	await tagLink.click({ modifiers: ["Meta"] });
	await page.waitForTimeout(1000);
	check(new URL(page.url()).searchParams.get("q")?.includes(tag), `Tag selection did not update the search: ${page.url()}`);
	check(errors.length === 0, "A literal application tag crashed standalone tag selection.");
	await tagLink.click({ modifiers: ["Meta"] });
	await page.waitForURL((url) => url.searchParams.get("q") === "synthetic", { timeout: 5000 });
	check(errors.length === 0, "Removing the tag filter caused an error.");
	await page.screenshot({ path: "../application-email-tags-evidence/standalone-tag-navigation.png" });
	return { result: "PASS", checks: ["literal application tag rendered", "regex-safe tag navigation", "modified click does not crash"] };
}
