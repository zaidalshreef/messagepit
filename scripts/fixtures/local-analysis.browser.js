/* Run only against the disposable standalone workspace on 8079/8179 and synthetic service on 8279. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(origin === "http://127.0.0.1:8079", "Use only the disposable standalone workspace.");
	const stats = async () => (await (await page.request.get("http://127.0.0.1:8279/stats")).json()).reports;
	const response = await page.request.post("http://127.0.0.1:8179/v3/mail/send", { data: {
		from: { email: "sender@example.test" },
		personalizations: [{ to: [{ email: "recipient@example.test" }] }],
		subject: "Synthetic service analysis",
		content: [{ type: "text/plain", value: "Synthetic body" }],
		attachments: [{ filename: "sample.txt", content: Buffer.from("synthetic-attachment").toString("base64"), type: "text/plain", disposition: "attachment" }],
	} });
	check(response.status() === 202, "Synthetic email was not captured.");
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.goto(origin + "/mailbox");
	await page.getByRole("link", { name: /Synthetic service analysis/ }).click();
	await page.getByRole("tab", { name: /Spam Analysis/ }).click();
	const analysis = page.locator("#nav-spam-check");
	await analysis.getByText("The complete email, including attachments, will be sent to the configured analysis service, which may be external.").waitFor();
	check((await stats()).length === 0, "The local service received an email before the explicit action.");
	await analysis.getByRole("button", { name: "Analyze email", exact: true }).click();
	await analysis.getByText("2 / 5", { exact: true }).waitFor();
	const reports = await stats();
	check(reports.length === 1 && reports[0].synthetic_subject && reports[0].synthetic_attachment, "The selected email and attachment did not reach the local service exactly once.");
	await page.reload();
	await page.getByRole("tab", { name: /Spam Analysis/ }).waitFor();
	check((await stats()).length === 1, "Reloading the message automatically started analysis.");
	return { result: "PASS", checks: ["local service receives nothing before action", "selected email and attachment after action", "no automatic retry on reload"] };
}
