/* Run only against the disposable standalone workspace on 8079/8179. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(origin === "http://127.0.0.1:8079", "Use only the disposable standalone workspace.");
	const pageErrors = [];
	const requests = [];
	page.on("pageerror", (error) => pageErrors.push(error.message));
	await page.route("**/api/v1/message/*/sa-check", (route) => {
		requests.push(route.request().url());
		return route.fulfill({ json: { Error: "", Score: 1, IsSpam: false, Rules: [] } });
	});
	const captured = await page.request.post("http://127.0.0.1:8179/v3/mail/send", { data: {
		from: { email: "sender@example.test" },
		personalizations: [{ to: [{ email: "recipient@example.test" }] }],
		subject: "Synthetic destination disclosure",
		content: [{ type: "text/plain", value: "Synthetic body" }],
	} });
	check(captured.status() === 202, "Synthetic email was not captured.");
	const configured = await (await page.request.get(origin + "/api/v1/webui")).json();
	check(configured.SpamAnalysisDestination.Kind === "network" && configured.SpamAnalysisDestination.Address === "127.0.0.1:1", "Configured destination was not disclosed.");
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.emulateMedia({ colorScheme: "light", reducedMotion: "reduce" });
	await page.goto(origin + "/mailbox");
	await page.getByRole("link", { name: /Synthetic destination disclosure/ }).click();
	await page.getByRole("tab", { name: /Spam Analysis/ }).click();
	const analysis = page.locator("#nav-spam-check");
	await analysis.getByText("Analysis destination", { exact: true }).waitFor();
	await analysis.getByText("127.0.0.1:1", { exact: true }).waitFor();
	await analysis.getByText("The connection to this address is not encrypted by DevLab.", { exact: true }).waitFor();
	check(requests.length === 0, "Viewing the destination started analysis.");
	await analysis.scrollIntoViewIfNeeded();
	await analysis.getByRole("button", { name: "Analyze email", exact: true }).focus();
	await page.keyboard.press("Enter");
	await analysis.getByText("1 / 5", { exact: true }).waitFor();
	check(requests.length === 1, "Explicit keyboard action did not start one analysis.");
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark", reducedMotion: "reduce" });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	await analysis.getByText("وجهة التحليل", { exact: true }).waitFor();
	await analysis.getByText("لا يشفّر DevLab الاتصال بهذا العنوان.", { exact: true }).waitFor();
	check(await analysis.locator("dl bdi").getAttribute("dir") === "ltr", "Destination direction was not isolated.");
	check(await analysis.locator("h2 bdi").textContent() === "1 / 5", "The score was not kept in its intended order.");
	const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
	check(layout.scroll <= layout.width && layout.dir === "rtl" && layout.theme === "dark", "Arabic mobile layout overflowed or used the wrong appearance.");
	const scoreBox = await analysis.getByText("الدرجة", { exact: true }).boundingBox();
	const ruleBox = await analysis.getByText("القاعدة", { exact: true }).boundingBox();
	check(scoreBox && ruleBox && (scoreBox.x >= ruleBox.x + ruleBox.width - 1 || ruleBox.x >= scoreBox.x + scoreBox.width - 1), "Result headings overlap in Arabic.");
	await analysis.scrollIntoViewIfNeeded();
	check(await analysis.getByRole("button", { name: "مساعدة", exact: true }).count() === 1, "The help action has no translated accessible name.");
	await analysis.locator('button[data-bs-target="#AboutSpamAnalysis"]').click();
	const help = page.locator("#AboutSpamAnalysis.show");
	await help.getByRole("button", { name: "ما تحليل الرسائل المزعجة؟" }).click();
	await help.getByText("يرسل تحليل الرسائل المزعجة البريد الإلكتروني كاملًا، بما فيه المرفقات، إلى خدمة التحليل المُعدّة. قد تكون الخدمة محلية أو خارجية.").waitFor();
	await help.locator(".btn-close").click();
	let kind = "external";
	await page.route("**/api/v1/webui", async (route) => {
		const response = await route.fetch();
		const data = await response.json();
		data.SpamAnalysisDestination = { Kind: kind, Address: "synthetic-secret" };
		return route.fulfill({ response, json: data });
	});
	for (const [state, text] of [["external", "خدمة خارجية؛ عنوانها مخفي."], ["socket", "مقبس محلي؛ مساره مخفي."], ["unknown", "الوجهة غير متاحة."]]) {
		kind = state;
		await page.reload();
		await page.getByRole("button", { name: "الفحوصات", exact: true }).click();
		await page.getByRole("tab", { name: /تحليل الرسائل المزعجة/ }).click();
		await analysis.getByText(text, { exact: true }).waitFor();
		check(!(await analysis.textContent()).includes("synthetic-secret"), "A hidden address appeared in the interface.");
	}
	check(requests.length === 1, "Reloading or changing the destination started analysis.");
	check(pageErrors.length === 0, "The analysis screen raised a page error.");
	return { result: "PASS", checks: ["configured destination", "explicit action", "Arabic dark mobile", "hidden external and socket values", "unavailable fallback"] };
}
