/* Run only against the disposable open workspace on 8074/8174. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(origin === "http://127.0.0.1:8074", "Use only the disposable SendGrid workspace.");
	const errors = [];
	page.on("pageerror", (error) => errors.push(error.message));
	const api = async (method, target, data) => {
		const response = await page.request.fetch(origin + target, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic setup failed (${response.status()}).`);
		const text = await response.text();
		return text ? JSON.parse(text) : null;
	};
	const group = await api("POST", "/api/v1/groups", { name: `Blind recipient browser ${Date.now()}` });
	const project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "Synthetic Bcc preview" });
	const environment = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
	const sent = await page.request.post("http://127.0.0.1:8174/v3/mail/send", {
		headers: { "X-DevLab-Environment": environment.id },
		data: {
			from: { email: "sender@example.test" }, subject: "Synthetic blind-recipient message",
			personalizations: [{ to: [{ email: "recipient@example.test" }], bcc: [{ email: "blind-browser@example.test", name: "فريق الاختبار" }] }],
			content: [{ type: "text/plain", value: "Synthetic message" }],
		},
	});
	check(sent.status() === 202, "The synthetic SendGrid message was not accepted.");
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.emulateMedia({ colorScheme: "light" });
	await page.goto(origin + `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(environment.id)}`);
	const english = page.getByRole("button", { name: "Switch to English" });
	if (await english.isVisible()) await english.click();
	await page.locator("#project-search").fill("bcc:blind-browser@example.test");
	await page.getByRole("button", { name: "Search", exact: true }).click();
	await page.getByRole("button", { name: /Synthetic blind-recipient message/ }).click();
	const detail = page.locator("#project-capture-detail");
	await detail.getByText("<blind-browser@example.test>", { exact: true }).waitFor();
	check(await detail.getByText("فريق الاختبار", { exact: true }).isVisible(), "Blind recipient name was lost.");
	const bcc = detail.locator(".devlab-email-metadata > div").filter({ has: page.getByText("Bcc", { exact: true }) });
	check((await bcc.count()) === 1 && (await bcc.textContent()).includes("blind-browser@example.test"), "Blind recipient is not labelled Bcc.");
	await page.screenshot({ path: "../sendgrid-bcc-capture-evidence/bcc-desktop.png" });
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark" });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
	check(layout.scroll <= layout.width && layout.dir === "rtl" && layout.theme === "dark", "Blind-recipient details overflow in Arabic dark mode.");
	await detail.getByText("<blind-browser@example.test>", { exact: true }).scrollIntoViewIfNeeded();
	await page.screenshot({ path: "../sendgrid-bcc-capture-evidence/bcc-mobile.png" });
	check(errors.length === 0, "Blind-recipient inspection raised a browser exception.");
	return { result: "PASS", checks: ["Bcc search", "Bcc label and recipient", "Arabic dark mobile"] };
}
