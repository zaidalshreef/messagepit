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
	const filter = async (label, click) => Promise.all([
		page.waitForResponse((response) => response.url().includes("/api/v1/search?") && response.status() === 200, { timeout: 8000 }).catch(() => { throw new Error(`${label}: search response missing; URL ${page.url()}`); }),
		click(),
	]);
	const literal = '  مرحبا "quoted" \\ qa[foo(test / <literal>  ';
	const long = "ش".repeat(1000);
	for (const [subject, tag] of [["Literal synthetic email", literal], ["Upper synthetic email", "Case"], ["Lower synthetic email", "case"], ["Long synthetic email", long]]) {
		const sent = await page.request.post("http://127.0.0.1:8179/email", {
			data: { From: "sender@example.test", To: "recipient@example.test", Subject: subject, TextBody: "Synthetic body", Tag: tag },
		});
		check(sent.status() === 200, "Synthetic tagged email was not captured.");
	}
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.goto(origin + "/search?q=synthetic");
	await page.getByText("Literal synthetic email", { exact: true }).first().waitFor();
	const sidebar = page.locator(".devlab-mail-sidebar");
	const literalLink = sidebar.locator("a").filter({ hasText: "مرحبا" });
	await literalLink.waitFor();
	await filter("select literal", () => literalLink.click({ modifiers: ["Meta"] }));
	const literalTerm = "tag-exact:" + JSON.stringify(literal);
	await page.waitForURL((url) => url.searchParams.get("q")?.includes(literalTerm));
	await page.getByText("Upper synthetic email", { exact: true }).waitFor({ state: "detached" });
	check(await page.getByText("Literal synthetic email", { exact: true }).count() === 1, "Exact literal tag did not match its email.");
	check(await page.getByText("Upper synthetic email", { exact: true }).count() === 0, "Exact literal tag included another email.");
	check(await literalLink.evaluate((node) => node.classList.contains("active")), "The selected literal tag was not marked active.");
	await filter("clear literal", () => literalLink.click({ modifiers: ["Meta"] }));
	await page.waitForURL((url) => url.searchParams.get("q") === "synthetic");
	await page.getByText("Upper synthetic email", { exact: true }).first().waitFor();
	const sidebarLinks = sidebar.locator("a");
	const upperIndex = await sidebarLinks.evaluateAll((nodes) => nodes.findIndex((node) => node.textContent.trim() === "Case"));
	check(upperIndex >= 0, "Case-sensitive tag was missing from the sidebar.");
	const upper = sidebarLinks.nth(upperIndex);
	const upperHref = await upper.getAttribute("href");
	await filter(`select case ${upperHref}`, () => upper.click());
	await page.waitForURL((url) => url.searchParams.get("q") === 'tag-exact:"Case"');
	await page.getByText("Lower synthetic email", { exact: true }).waitFor({ state: "detached" });
	await page.getByText("Upper synthetic email", { exact: true }).first().waitFor();
	check(await page.getByText("Lower synthetic email", { exact: true }).count() === 0, "Exact filter merged tags with different case.");
	const listBadge = page.locator("#message-page a.badge").filter({ hasText: "Case" }).first();
	check(new URL(await listBadge.getAttribute("href"), origin).searchParams.get("q") === 'tag-exact:"Case"', "List tag did not use the exact filter.");
	await page.getByText("Upper synthetic email", { exact: true }).first().click();
	await page.waitForURL((url) => url.pathname.startsWith("/view/"));
	const detailBadge = page.locator("a.badge").filter({ hasText: "Case" }).first();
	await detailBadge.waitFor();
	check(new URL(await detailBadge.getAttribute("href"), origin).searchParams.get("q") === 'tag-exact:"Case"', "Detail tag did not use the exact filter.");
	await page.goto(origin + "/search?" + new URLSearchParams({ q: 'synthetic -tag-exact:"Case"' }));
	await page.getByText("Lower synthetic email", { exact: true }).first().waitFor();
	check(await page.getByText("Upper synthetic email", { exact: true }).count() === 0, "Excluded exact tag was included in the results.");
	check(!(await upper.evaluate((node) => node.classList.contains("active"))), "An excluded tag was shown as positively selected.");
	await filter("clear excluded case", () => upper.click({ modifiers: ["Meta"] }));
	await page.waitForURL((url) => url.searchParams.get("q") === "synthetic");
	await page.getByText("Upper synthetic email", { exact: true }).first().waitFor();
	await page.goto(origin + "/search?q=synthetic");
	await page.getByText("Long synthetic email", { exact: true }).first().waitFor();
	const longLink = sidebar.locator("a").filter({ hasText: long });
	await filter("select long", () => longLink.click());
	await page.waitForURL((url) => url.searchParams.get("q") === "tag-exact:" + JSON.stringify(long));
	await page.getByText("Upper synthetic email", { exact: true }).waitFor({ state: "detached" });
	await page.getByText("Long synthetic email", { exact: true }).first().waitFor();
	check(await page.getByText("Upper synthetic email", { exact: true }).count() === 0, "Long tag filter included another email.");
	check(errors.length === 0, "Exact tag navigation raised a browser error.");
	const bounds = await page.locator("#message-page .devlab-legacy-tag").first().evaluate((node) => ({ tag: node.getBoundingClientRect().width, parent: node.parentElement.getBoundingClientRect().width }));
	check(bounds.tag <= bounds.parent + 1, "The long tag overflows the capture list.");
	await page.screenshot({ path: "../standalone-exact-tags-evidence/standalone-exact-tag.png" });
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark", reducedMotion: "reduce" });
	await page.getByRole("button", { name: "Open mailbox menu" }).click();
	await page.locator("#offcanvas.show").waitFor();
	const mobile = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth }));
	check(mobile.scroll <= mobile.width, "Long tags overflow the mobile page.");
	await page.screenshot({ path: "../standalone-exact-tags-evidence/standalone-exact-tag-mobile.png" });
	return { result: "PASS", checks: ["literal Unicode and punctuation", "combined filter toggle", "case-sensitive selection", "1000-character tag", "responsive rendering"] };
}
