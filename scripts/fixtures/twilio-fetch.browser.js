/* Run only against disposable open (8060/1860) or standalone (8062/1862) workspaces. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(["http://127.0.0.1:8060", "http://127.0.0.1:8062"].includes(origin), "Use only a disposable Twilio workspace.");
	const open = origin.endsWith(":8060");
	const errors = [];
	page.on("pageerror", (error) => errors.push(error.message));
	const api = async (method, path, data) => {
		const response = await page.request.fetch(origin + path, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic setup failed (${response.status()}).`);
		return response.json();
	};
	let group, project, environment;
	if (open) {
		group = await api("POST", "/api/v1/groups", { name: `SID search ${Date.now()}` });
		project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "Synthetic SID search" });
		environment = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
	}
	const body = `Synthetic SID search ${Date.now()}`;
	const form = new URLSearchParams({ From: "+15550001111", To: "+15552223333", Body: body });
	const headers = { "Content-Type": "application/x-www-form-urlencoded" };
	if (open) headers["X-DevLab-Environment"] = environment.id;
	const response = await page.request.post(`http://127.0.0.1:${open ? 1860 : 1862}/2010-04-01/Accounts/ACsynthetic/Messages.json`, { headers, data: form.toString() });
	check(response.status() === 201, "Synthetic Twilio message was not captured.");
	const { sid } = await response.json();
	check(/^SM[0-9a-f]{32}$/.test(sid), "The returned SMS SID is not provider-shaped.");
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.emulateMedia({ colorScheme: "light" });
	await page.goto(open ? origin + `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(environment.id)}` : origin + "/sms");
	const english = page.getByRole("button", { name: "Switch to English" });
	if (await english.isVisible()) await english.click();
	if (open) {
		await page.getByRole("button", { name: "SMS", exact: true }).click();
		await page.locator("#project-search").fill(sid);
		await page.getByRole("button", { name: "Search", exact: true }).click();
		await page.getByRole("button", { name: new RegExp(body) }).click();
	} else {
		await page.getByRole("textbox", { name: "Search SMS" }).fill(sid);
		await page.getByRole("textbox", { name: "Search SMS" }).press("Enter");
		await page.getByRole("link", { name: new RegExp(body) }).click();
	}
	const id = page.getByText(sid, { exact: true });
	await id.waitFor({ timeout: 4000 });
	check(await id.count() === 1, "The selected message does not show its ID.");
	check((await page.getByText("Message ID", { exact: false }).count()) > 0, "The selected message does not label its ID.");
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark" });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
	check(layout.scroll <= layout.width && layout.dir === "rtl" && layout.theme === "dark", "Message ID overflowed in Arabic dark mode.");
	check((await page.getByText("معرّف الرسالة", { exact: false }).count()) > 0, "Message ID label was not localized.");
	if (!open) {
		const clipped = await page.locator("table.devlab-sms-metadata").evaluate((table) => [...table.querySelectorAll("th, td")].some((cell) => cell.scrollWidth > cell.clientWidth + 1));
		check(!clipped, "Standalone message ID was clipped.");
	}
	await id.scrollIntoViewIfNeeded();
	await page.screenshot({ path: `../twilio-fetch-evidence/${open ? "open" : "standalone"}-mobile.png` });
	check(errors.length === 0, "Message inspection raised a browser exception.");
	return { result: "PASS", mode: open ? "open" : "standalone", checks: ["search by provider SID", "ID label", "Arabic dark mobile"] };
}
