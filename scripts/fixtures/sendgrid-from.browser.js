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
	const group = await api("POST", "/api/v1/groups", { name: `SendGrid sender browser ${Date.now()}` });
	const project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "Synthetic sender preview" });
	const environment = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
	const sent = await page.request.post("http://127.0.0.1:8174/v3/mail/send", {
		headers: { "X-DevLab-Environment": environment.id },
		data: {
			from: { email: "default@example.test", name: "Default Sender" },
			subject: "Default sender",
			reply_to_list: [{ email: "first@example.test", name: "فريق الرد" }, { email: "second@example.test", name: "Second" }],
			personalizations: [
				{ to: [{ email: "one@example.test" }], subject: "Personalized sender", from: { email: "special@example.test", name: "فريق المختبر" } },
				{ to: [{ email: "two@example.test" }] },
			],
			content: [{ type: "text/plain", value: "Synthetic sender check" }],
		},
	});
	check(sent.status() === 202, "The synthetic SendGrid message was not accepted.");
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.emulateMedia({ colorScheme: "light" });
	await page.goto(origin + `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(environment.id)}`);
	const english = page.getByRole("button", { name: "Switch to English" });
	if (await english.isVisible()) await english.click();
	const personal = page.getByRole("button", { name: /Personalized sender/ });
	await personal.waitFor();
	check((await personal.textContent()).includes("فريق المختبر"), "The list did not show the personalized sender.");
	await personal.click();
	const detail = page.locator("#project-capture-detail");
	const from = detail.locator(".devlab-email-metadata div").filter({ has: page.getByText("From", { exact: true }) });
	await from.getByText("فريق المختبر", { exact: true }).waitFor();
	check((await from.textContent()).includes("special@example.test"), "The detail showed the wrong sender address.");
	const replies = detail.locator(".devlab-email-metadata div").filter({ has: page.getByText("Reply-To", { exact: true }) });
	await replies.getByText("فريق الرد", { exact: true }).waitFor();
	check((await replies.textContent()).includes("first@example.test") && (await replies.textContent()).includes("second@example.test"), "The detail did not show both reply addresses.");
	await page.getByRole("button", { name: /Default sender/ }).click();
	await from.getByText("Default Sender", { exact: true }).waitFor();
	check((await from.textContent()).includes("default@example.test"), "The global sender fallback changed.");
	await page.getByRole("button", { name: /Personalized sender/ }).click();
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark" });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
	check(layout.scroll <= layout.width && layout.dir === "rtl" && layout.theme === "dark", "Sender details overflow in Arabic dark mode.");
	await detail.getByText("فريق المختبر", { exact: true }).scrollIntoViewIfNeeded();
	await page.screenshot({ path: "../sendgrid-reply-evidence/reply-mobile-rtl-dark.png" });
	check(errors.length === 0, "The sender view raised a browser exception.");
	return { result: "PASS", checks: ["personalized sender in list and detail", "global fallback", "multiple reply addresses", "Arabic dark mode at mobile width"] };
}
