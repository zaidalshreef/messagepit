/* Run only against a disposable standalone workspace on 8079/8179. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(origin === "http://127.0.0.1:8079", "Use only the disposable standalone workspace.");
	const forbidden = /mailgun|postmark|senaei|senaie|laravel|compass|oursms|twilio|sendgrid|symfony|mailpit|spamassassin/i;
	await page.route("**/api/v1/message/*/sa-check", (route) => route.fulfill({ json: { Error: "Synthetic failure from postmark.example", Score: 0, Rules: [] } }));
	const response = await page.request.post("http://127.0.0.1:8179/v3/mail/send", { data: {
		from: { email: "sender@example.test" },
		personalizations: [{ to: [{ email: "recipient@example.test" }] }],
		subject: "Synthetic analysis message",
		content: [{ type: "text/plain", value: "Synthetic body" }],
	} });
	check(response.status() === 202, "Synthetic email was not captured.");
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.goto(origin + "/mailbox");
	await page.getByRole("link", { name: /Synthetic analysis message/ }).click();
	await page.getByRole("tab", { name: /Spam Analysis/ }).click();
	const analysis = page.locator("#nav-spam-check");
	await analysis.getByRole("button", { name: "Analyze email", exact: true }).click();
	await analysis.getByText("Analysis could not be completed. Try again or ask your administrator to check the service.", { exact: true }).waitFor();
	check(!forbidden.test(await analysis.textContent()), "Analysis error exposes a provider or application name.");
	await analysis.locator('button[data-bs-target="#AboutSpamAnalysis"]').click();
	const help = page.locator("#AboutSpamAnalysis.show");
	await help.waitFor();
	await help.getByRole("button", { name: "What is Spam Analysis?" }).click();
	await help.getByText("Spam analysis sends the complete email, including attachments, to the configured analysis service. The service may be local or external.").waitFor();
	check(!forbidden.test(await help.textContent()), "Analysis help contains a provider or application name.");
	const schemaResponse = await page.request.get(origin + "/api/v1/swagger.json");
	check(schemaResponse.ok(), "API documentation could not be loaded.");
	const schema = await schemaResponse.json();
	const humanCopy = [];
	const visit = (value) => {
		if (Array.isArray(value)) value.forEach(visit);
		else if (value && typeof value === "object") for (const [key, child] of Object.entries(value)) {
			if (["summary", "description", "example"].includes(key) && typeof child === "string") humanCopy.push(child);
			else visit(child);
		}
	};
	visit(schema);
	check(!forbidden.test(humanCopy.join("\n")), "An API description or example contains a provider or application name.");
	return { result: "PASS", checks: ["neutral analysis help", "service disclosure", "analysis failure", "neutral API descriptions"] };
}
