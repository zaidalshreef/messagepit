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
	const group = await api("POST", "/api/v1/groups", { name: `SendGrid browser ${Date.now()}` });
	const project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "Synthetic attachment preview" });
	const environment = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
	const sent = await page.request.post("http://127.0.0.1:8174/v3/mail/send", {
		headers: { "X-DevLab-Environment": environment.id },
		data: {
			from: { email: "sender@example.test" },
			personalizations: [{ to: [{ email: "recipient@example.test" }] }],
			subject: "Synthetic SendGrid browser attachments",
			content: [{ type: "text/html", value: '<p>Synthetic HTML <img alt="Synthetic logo" src="cid:synthetic-logo"></p>' }],
			attachments: [
				{ content: "AAECA/7/Clg=", filename: "تقرير QA.bin" },
				{ content: "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVR4nGMQMgkDAAD4AJ3MaiF4AAAAAElFTkSuQmCC", filename: "logo.png", type: "image/png", disposition: "inline", contentId: "synthetic-logo" },
			],
		},
	});
	check(sent.status() === 202, "The synthetic SendGrid message was not accepted.");
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.emulateMedia({ colorScheme: "light" });
	await page.goto(origin + `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(environment.id)}`);
	const english = page.getByRole("button", { name: "Switch to English" });
	if (await english.isVisible()) await english.click();
	await page.getByRole("button", { name: /Synthetic SendGrid browser attachments/ }).click();
	const detail = page.locator("#project-capture-detail");
	await detail.getByRole("link", { name: "تقرير QA.bin", exact: true }).waitFor();
	await detail.getByRole("link", { name: "logo.png", exact: true }).waitFor();
	const download = await page.request.get(new URL(await detail.getByRole("link", { name: "تقرير QA.bin", exact: true }).getAttribute("href"), origin).href);
	check(download.status() === 200 && (await download.body()).equals(Buffer.from([0, 1, 2, 3, 254, 255, 10, 88])), "The downloadable file changed.");
	await page.waitForFunction(() => document.querySelector('iframe[title="Email preview"]')?.getAttribute("srcdoc")?.includes("data:image/png;base64,"), null, { timeout: 5000 });
	const frame = await (await page.locator('iframe[title="Email preview"]').elementHandle()).contentFrame();
	await frame.waitForFunction(() => document.querySelector('img[alt="Synthetic logo"]')?.naturalWidth === 1, null, { timeout: 5000 });
	const isolated = await frame.locator('img[alt="Synthetic logo"]').evaluate(() => {
		try { return !window.parent.document; } catch { return true; }
	});
	check(isolated, "The inline image preview was not isolated.");
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark" });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
	check(layout.scroll <= layout.width && layout.dir === "rtl" && layout.theme === "dark", "Attachment details overflow in Arabic dark mode.");
	await detail.getByRole("link", { name: "تقرير QA.bin", exact: true }).scrollIntoViewIfNeeded();
	await page.screenshot({ path: "../sendgrid-attachment-evidence/attachments-mobile-rtl-dark.png" });
	check(errors.length === 0, "The attachment view raised a browser exception.");
	return { result: "PASS", checks: ["downloadable attachment", "inline image", "isolated preview", "Arabic dark mode at mobile width"] };
}
