/* Run only against the disposable standalone workspace on 8079/8179. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(origin === "http://127.0.0.1:8079", "Use only the disposable standalone workspace.");
	const requests = [];
	let release;
	let started;
	const held = new Promise((resolve) => { release = resolve; });
	const loading = new Promise((resolve) => { started = resolve; });
	await page.route("**/api/v1/message/*/sa-check", async (route) => {
		requests.push(route.request().url());
		if (requests.length === 1) return route.fulfill({ status: 503, body: "Synthetic analysis unavailable" });
		if (requests.length === 3) {
			started();
			await held;
			try { await route.fulfill({ json: { Error: "", Score: 9, IsSpam: true, Rules: [] } }); } catch { /* The request may have been cancelled. */ }
			return;
		}
		return route.fulfill({ json: { Error: "", Score: requests.length === 2 ? 2 : 4, IsSpam: false, Rules: [] } });
	});
	for (const subject of ["Synthetic explicit analysis", "Synthetic second analysis"]) {
		const response = await page.request.post("http://127.0.0.1:8179/v3/mail/send", { data: {
			from: { email: "sender@example.test" },
			personalizations: [{ to: [{ email: "recipient@example.test" }] }],
			subject,
			content: [{ type: "text/plain", value: "Synthetic body" }],
		} });
		check(response.status() === 202, "Synthetic email was not captured.");
	}
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.goto(origin + "/mailbox");
	await page.getByRole("link", { name: /Synthetic explicit analysis/ }).click();
	await page.getByRole("tab", { name: /Spam Analysis/ }).waitFor();
	await page.waitForTimeout(300);
	check(requests.length === 0, "Opening an email automatically started analysis.");
	await page.getByRole("tab", { name: /Spam Analysis/ }).click();
	const analysis = page.locator("#nav-spam-check");
	await analysis.getByText("The complete email, including attachments, will be sent to the configured analysis service, which may be external.").waitFor();
	check(requests.length === 0, "Opening the analysis tab automatically started analysis.");
	await analysis.getByRole("button", { name: "Analyze email", exact: true }).focus();
	await page.keyboard.press("Enter");
	await analysis.getByText("Analysis could not be completed. Try again or ask your administrator to check the service.", { exact: true }).waitFor();
	check(requests.length === 1, "A failed analysis should make one request.");
	await analysis.getByRole("button", { name: "Analyze again", exact: true }).click();
	await analysis.getByText("2 / 5", { exact: true }).waitFor();
	check(requests.length === 2 && requests[0] === requests[1], "Retry did not analyze the selected email exactly once.");
	await analysis.getByRole("button", { name: "Analyze again", exact: true }).click();
	await Promise.race([loading, new Promise((_, reject) => setTimeout(() => reject(new Error("Pending analysis did not start.")), 5000))]);
	check(await analysis.getByRole("button", { name: "Analyzing…", exact: true }).isDisabled(), "A duplicate analysis can start while one is pending.");
	await page.locator("#MessageList").getByRole("link", { name: /Synthetic second analysis/ }).click();
	await page.getByRole("tab", { name: /Spam Analysis/ }).click();
	release();
	await page.waitForTimeout(300);
	check(requests.length === 3, "Changing email automatically started analysis.");
	check(await analysis.getByText("9 / 5", { exact: true }).count() === 0, "The previous email's delayed result appeared on the new email.");
	await analysis.getByRole("button", { name: "Analyze email", exact: true }).click();
	await analysis.getByText("4 / 5", { exact: true }).waitFor();
	check(requests.length === 4 && requests[3] !== requests[2], "The selected second email was not analyzed.");
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	await analysis.getByText("ستُرسل رسالة البريد كاملة، بما فيها المرفقات، إلى خدمة التحليل المُعدّة، وقد تكون خارجية.").waitFor();
	await analysis.getByRole("button", { name: "إعادة التحليل", exact: true }).waitFor();
	check(requests.length === 4, "Changing language automatically started analysis.");
	return { result: "PASS", checks: ["no automatic analysis", "disclosure before action", "keyboard action", "failure and retry", "pending state", "message change and stale response", "Arabic disclosure"] };
}
