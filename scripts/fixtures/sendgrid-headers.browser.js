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
	const group = await api("POST", "/api/v1/groups", { name: `Header browser ${Date.now()}` });
	const project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "Synthetic header preview" });
	const environment = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
	const sent = await page.request.post("http://127.0.0.1:8174/v3/mail/send", {
		headers: { "X-DevLab-Environment": environment.id },
		data: {
			from: { email: "sender@example.test" }, subject: "Synthetic personalized headers",
			headers: { "X-Trace": "global" },
			personalizations: [{ to: [{ email: "recipient@example.test" }], headers: { "x-trace": "recipient-specific" } }],
			content: [{ type: "text/plain", value: "Synthetic body" }],
		},
	});
	check(sent.status() === 202, "The synthetic SendGrid message was not accepted.");
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.emulateMedia({ colorScheme: "light" });
	await page.goto(origin + `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(environment.id)}`);
	const english = page.getByRole("button", { name: "Switch to English" });
	if (await english.isVisible()) await english.click();
	await page.getByRole("button", { name: /Synthetic personalized headers/ }).click();
	const detail = page.locator("#project-capture-detail");
	await detail.getByRole("button", { name: "Headers", exact: true }).click();
	const region = page.getByRole("region", { name: "Email headers" });
	await region.getByText("recipient-specific", { exact: true }).waitFor();
	check(await region.getByText("global", { exact: true }).count() === 0, "The global value replaced the recipient override.");
	await region.getByRole("searchbox", { name: "Filter headers" }).fill("X-Trace");
	check(await region.getByText("recipient-specific", { exact: true }).isVisible(), "The recipient header was not searchable.");
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark" });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
	check(layout.scroll <= layout.width && layout.dir === "rtl" && layout.theme === "dark", "Header details overflow in Arabic dark mode.");
	const row = await page.locator(".devlab-inspection-list > div").first().evaluate((element) => {
		const label = element.querySelector("dt").getBoundingClientRect();
		const value = element.querySelector("dd").getBoundingClientRect();
		return { labelBottom: label.bottom, valueTop: value.top, valueWidth: value.width };
	});
	check(row.valueTop >= row.labelBottom && row.valueWidth >= 140, "The mobile header value is squeezed beside its label.");
	await page.getByText("recipient-specific", { exact: true }).scrollIntoViewIfNeeded();
	await page.screenshot({ path: "../sendgrid-personalization-headers-evidence/headers-mobile.png" });
	check(errors.length === 0, "Header inspection raised a browser exception.");
	return { result: "PASS", checks: ["personalized override", "header filter", "Arabic dark mobile"] };
}
