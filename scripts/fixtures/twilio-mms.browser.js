/* Run only against disposable open (8060/1860) or standalone (8062/1862) workspaces. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(["http://127.0.0.1:8060", "http://127.0.0.1:8062"].includes(origin), "Use only a disposable MMS workspace.");
	const open = origin.endsWith(":8060");
	const errors = [];
	const externalRequests = [];
	page.on("pageerror", (error) => errors.push(error.message));
	page.on("request", (request) => { if (new URL(request.url()).hostname === "media.example.test") externalRequests.push(request.url()); });
	const api = async (method, target, data) => {
		const response = await page.request.fetch(origin + target, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic setup failed (${response.status()}).`);
		const text = await response.text();
		return text ? JSON.parse(text) : null;
	};
	let group, project, environment;
	if (open) {
		group = await api("POST", "/api/v1/groups", { name: `MMS browser ${Date.now()}` });
		project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "Synthetic media preview" });
		environment = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
	}
	const urls = ["https://media.example.test/one.png?token=synthetic&part=1", "https://media.example.test/" + "long-segment-".repeat(28) + "two.pdf"];
	const form = new URLSearchParams({ From: "+15550001111", To: "+15552223333" });
	for (const url of urls) form.append("MediaUrl", url);
	const headers = { "Content-Type": "application/x-www-form-urlencoded" };
	if (open) headers["X-DevLab-Environment"] = environment.id;
	const response = await page.request.post(`http://127.0.0.1:${open ? 1860 : 1862}/2010-04-01/Accounts/ACsynthetic/Messages.json`, { headers, data: form.toString() });
	check(response.status() === 201, "Media-only message was not captured.");
	const captured = await response.json();
	check(captured.num_media === "2" && captured.body === "", "The media response changed.");
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.emulateMedia({ colorScheme: "light" });
	if (open) {
		await page.goto(origin + `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(environment.id)}`);
		const english = page.getByRole("button", { name: "Switch to English" });
		if (await english.isVisible()) await english.click();
		await page.getByRole("button", { name: "SMS", exact: true }).click();
		const row = page.getByRole("button", { name: /\+15550001111/ });
		await row.waitFor();
		check((await row.textContent()).includes("Media links") && (await row.textContent()).includes("2"), "Media count is missing from the list.");
		await row.click();
	} else {
		await page.goto(origin + "/sms");
		const english = page.getByRole("button", { name: "Switch to English" });
		if (await english.isVisible()) await english.click();
		const row = page.getByRole("link", { name: /Media links.*2/ }).first();
		await row.waitFor();
		await row.click();
	}
	const section = page.locator(".devlab-sms-media");
	await section.getByRole("heading", { name: /Media links/ }).waitFor();
	for (const url of urls) check(await section.getByText(url, { exact: true }).count() === 1, "A media URL changed or was not displayed.");
	check(await section.locator("a, img, video, audio, iframe").count() === 0, "Media was opened or linked automatically.");
	await page.screenshot({ path: `../twilio-mms-evidence/${open ? "open" : "standalone"}-desktop-final.png` });
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark" });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	await section.getByRole("heading", { name: /روابط الوسائط/ }).waitFor();
	if (!open) {
		const numbers = page.locator('td.privacy bdi[dir="ltr"]');
		check(await numbers.count() === 2 && await numbers.nth(0).textContent() === "+15550001111" && await numbers.nth(1).textContent() === "+15552223333", "Phone numbers are not isolated left-to-right in the Arabic detail view.");
	}
	const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
	check(layout.scroll <= layout.width && layout.dir === "rtl" && layout.theme === "dark", "MMS inspection overflows in Arabic dark mode.");
	await section.scrollIntoViewIfNeeded();
	await page.screenshot({ path: `../twilio-mms-evidence/${open ? "open" : "standalone"}-mobile-final.png` });
	check(errors.length === 0 && externalRequests.length === 0, "Media inspection raised an exception or requested an external URL.");
	return { result: "PASS", mode: open ? "open" : "standalone", checks: ["media-only discovery", "verbatim selectable links", "no external requests", "Arabic dark mobile"] };
}
