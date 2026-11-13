/* Run only against the disposable standalone workspace on 8079/8179. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	check(new URL(page.url()).origin === "http://127.0.0.1:8079", "Use only the disposable standalone workspace.");
	const errors = [];
	page.on("pageerror", (error) => errors.push(error.message));
	const response = await page.request.post("http://127.0.0.1:8179/email", { data: {
		From: "sender@example.test", To: "recipient@example.test", Subject: "Synthetic legacy metadata", TextBody: "Synthetic body",
		Metadata: { scenario: "standalone-meta-qa", unsafe: "<img src=x onerror=alert(1)>" },
	} });
	check(response.status() === 200, "Standalone Postmark capture failed.");
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.goto("http://127.0.0.1:8079/mailbox");
	await page.getByRole("link", { name: /Synthetic legacy metadata/ }).click();
	await page.getByRole("heading", { name: "Application metadata", exact: true }).waitFor();
	await page.getByText("standalone-meta-qa", { exact: true }).waitFor();
	await page.getByText("<img src=x onerror=alert(1)>", { exact: true }).waitFor();
	check(await page.locator(".devlab-capture-metadata img").count() === 0, "Metadata was interpreted as markup.");
	await page.screenshot({ path: "../message-metadata-evidence/standalone-details.png" });
	check(errors.length === 0, "Standalone metadata raised a browser exception.");
	return { result: "PASS", mode: "standalone", checks: ["capture", "legacy message detail", "safe text rendering"] };
}
