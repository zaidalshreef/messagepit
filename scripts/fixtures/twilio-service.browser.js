/* Run only against disposable open (8060/1860) or standalone (8062/1862) workspaces. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(["http://127.0.0.1:8060", "http://127.0.0.1:8062"].includes(origin), "Use only a disposable service workspace.");
	const open = origin.endsWith(":8060");
	const errors = [];
	page.on("pageerror", (error) => errors.push(error.message));
	const api = async (method, target, data) => {
		const response = await page.request.fetch(origin + target, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic setup failed (${response.status()}).`);
		const text = await response.text();
		return text ? JSON.parse(text) : null;
	};
	let group, project, environment;
	if (open) {
		group = await api("POST", "/api/v1/groups", { name: `Service browser ${Date.now()}` });
		project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "Synthetic service preview" });
		environment = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
	}
	const sid = "MG0123456789abcdef0123456789abcdef";
	const form = new URLSearchParams({ To: "+15552223333", Body: "Synthetic service message", MessagingServiceSid: sid });
	const headers = { "Content-Type": "application/x-www-form-urlencoded" };
	if (open) headers["X-DevLab-Environment"] = environment.id;
	const response = await page.request.post(`http://127.0.0.1:${open ? 1860 : 1862}/2010-04-01/Accounts/ACsynthetic/Messages.json`, { headers, data: form.toString() });
	check(response.status() === 201 && (await response.json()).status === "accepted", "Service-selected sender was not captured.");
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.emulateMedia({ colorScheme: "light" });
	if (open) {
		await page.goto(origin + `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(environment.id)}`);
		const english = page.getByRole("button", { name: "Switch to English" });
		if (await english.isVisible()) await english.click();
		await page.getByRole("button", { name: "SMS", exact: true }).click();
		const row = page.getByRole("button", { name: /Sender not selected/ });
		await row.waitFor();
		await row.click();
	} else {
		await page.goto(origin + "/sms");
		const english = page.getByRole("button", { name: "Switch to English" });
		if (await english.isVisible()) await english.click();
		const row = page.getByRole("link", { name: /Sender not selected/ }).first();
		await row.waitFor();
		await row.click();
	}
	await page.getByText(sid, { exact: true }).waitFor();
	check((await page.getByText("Sender not selected", { exact: true }).count()) > 0, "Missing sender was not explained.");
	await page.screenshot({ path: `../twilio-messaging-service-evidence/${open ? "open" : "standalone"}-desktop.png` });
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark" });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	await page.getByText("معرّف خدمة الرسائل").waitFor();
	const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
	check(layout.scroll <= layout.width && layout.dir === "rtl" && layout.theme === "dark", "Service details overflow in Arabic dark mode.");
	if (!open) {
		const table = await page.locator("table").evaluate((element) => ({
			left: element.getBoundingClientRect().left,
			right: element.getBoundingClientRect().right,
			clipped: [...element.querySelectorAll("th, td")].some((cell) => cell.scrollWidth > cell.clientWidth + 1),
		}));
		check(table.left >= 0 && table.right <= layout.width && !table.clipped, "Service metadata is clipped in the mobile viewport.");
	}
	await page.getByText(sid, { exact: true }).scrollIntoViewIfNeeded();
	await page.screenshot({ path: `../twilio-messaging-service-evidence/${open ? "open" : "standalone"}-mobile.png` });
	check(errors.length === 0, "Service inspection raised a browser exception.");
	return { result: "PASS", mode: open ? "open" : "standalone", checks: ["service capture", "unselected sender", "service ID", "Arabic dark mobile"] };
}
