/* Run only against the disposable open workspace on ports 18051–18351. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(origin === "http://127.0.0.1:18051", "Use only the disposable cursor workspace.");
	await page.setViewportSize({ width: 1440, height: 1000 });
	await page.emulateMedia({ colorScheme: "light" });
	const errors = [];
	page.on("pageerror", (error) => errors.push(error.message));
	const api = async (method, path, data) => {
		const response = await page.request.fetch(origin + path, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic workspace setup returned ${response.status()}.`);
		const text = await response.text();
		return text ? JSON.parse(text) : null;
	};
	const group = await api("POST", "/api/v1/groups", { name: `Cursor browser fixture ${Date.now()}` });
	const environments = [];
	for (const name of ["Visible cursor project", "Other cursor project"]) {
		const project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name });
		const environment = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
		environments.push({ project, environment });
	}
	const send = async (kind, number, environment = environments[0].environment.id) => {
		const marker = `cursor-fixture-${kind}-${number}`;
		const headers = { "X-DevLab-Environment": environment };
		let response;
		if (kind === "email") {
			response = await page.request.post("http://127.0.0.1:18151/v3/mail/send", { headers, data: { from: { email: "sender@example.test" }, subject: marker, personalizations: [{ to: [{ email: "recipient@example.test" }] }], content: [{ type: "text/plain", value: marker }] } });
			check(response.status() === 202, "Synthetic email capture failed.");
		} else if (kind === "sms") {
			response = await page.request.post("http://127.0.0.1:18251/2010-04-01/Accounts/ACsynthetic/Messages.json", { headers, form: { From: "+15550001111", To: "+15552223333", Body: marker } });
			check(response.status() === 201, "Synthetic SMS capture failed.");
		} else {
			response = await page.request.post(`http://127.0.0.1:18351/${marker}`, { headers, data: marker });
			check(response.ok(), "Synthetic webhook capture failed.");
		}
	};
	for (let index = 0; index < 55; index++) await Promise.all(["email", "sms", "webhook"].map((kind) => send(kind, index)));
	await Promise.all(["email", "sms", "webhook"].map((kind) => send(kind, 999, environments[1].environment.id)));
	const current = environments[0];
	await page.goto(origin + `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(current.project.id)}&environment=${encodeURIComponent(current.environment.id)}`);
	const english = page.getByRole("button", { name: "Switch to English" });
	if (await english.isVisible()) await english.click();
	await page.getByText("Live updates on").waitFor();
	const rows = page.locator("#project-capture-list button.list-group-item");
	const markers = async () => (await rows.allTextContents()).map((text) => text.match(/cursor-fixture-(?:email|sms|webhook)-\d+/)?.[0]).filter(Boolean);
	for (const [kind, label] of [["email", "Email"], ["sms", "SMS"], ["webhook", "Webhooks"]]) {
		await page.getByRole("button", { name: label, exact: true }).click();
		await page.waitForFunction((channel) => {
			const records = [...document.querySelectorAll("#project-capture-list button.list-group-item")];
			return records.length === 50 && records.every((record) => record.textContent.includes(`cursor-fixture-${channel}-`));
		}, kind);
		const first = await markers();
		check(first.length === 50 && new Set(first).size === 50 && first.every((item) => item.startsWith(`cursor-fixture-${kind}-`)), `${kind} first page was incomplete or out of scope.`);
		await rows.first().click();
		await page.locator('#project-capture-list button.list-group-item[aria-pressed="true"]').waitFor();
		await page.waitForTimeout(5);
		await send(kind, 100);
		await page.getByRole("button", { name: "New activity · Refresh" }).waitFor();
		const nextResponse = page.waitForResponse((response) => response.url().includes(`/environments/${current.environment.id}/`) && new URL(response.url()).searchParams.get("cursor") && response.status() === 200);
		await page.getByRole("button", { name: "Next", exact: true }).click();
		await nextResponse;
		await page.waitForFunction(() => document.querySelectorAll("#project-capture-list button.list-group-item").length === 5);
		const second = await markers();
		const combined = [...first, ...second];
		check(new Set(combined).size === 55 && !combined.includes(`cursor-fixture-${kind}-100`) && !combined.some((item) => item.endsWith("-999")), `${kind} pagination skipped or repeated a capture.`);
		await page.getByRole("button", { name: "Previous", exact: true }).click();
		await rows.nth(49).waitFor();
		check(await page.getByRole("button", { name: "Previous", exact: true }).isDisabled(), `${kind} previous page did not return to the beginning.`);
	}
	await page.getByRole("button", { name: "All", exact: true }).click();
	await page.getByRole("textbox", { name: "Search captured data" }).fill("cursor-fixture");
	await page.getByRole("button", { name: "Search", exact: true }).click();
	await rows.nth(59).waitFor();
	await rows.first().click();
	await page.locator('#project-capture-list button.list-group-item[aria-pressed="true"]').waitFor();
	await page.waitForTimeout(5);
	await Promise.all(["email", "sms", "webhook"].map((kind) => send(kind, 200)));
	await page.getByRole("button", { name: "New activity · Refresh" }).waitFor();
	for (const label of ["Email", "SMS", "Webhooks"]) {
		const more = page.getByRole("button", { name: `Load more ${label}`, exact: true });
		while (await more.isVisible()) {
			const count = await rows.count();
			await more.click();
			await page.waitForFunction((previous) => document.querySelectorAll("#project-capture-list button.list-group-item").length > previous, count);
		}
	}
	const all = await markers();
	check(all.length === 168 && new Set(all).size === 168 && !all.some((item) => item.endsWith("-200") || item.endsWith("-999")), "Combined search skipped, repeated or crossed a scope.");
	await page.getByRole("textbox", { name: "Search captured data" }).fill("");
	await page.getByRole("button", { name: "Email", exact: true }).click();
	await page.waitForFunction(() => {
		const records = [...document.querySelectorAll("#project-capture-list button.list-group-item")];
		return records.length === 50 && records.every((record) => record.textContent.includes("cursor-fixture-email-"));
	});
	const lastPage = page.waitForResponse((response) => response.url().includes(`/environments/${current.environment.id}/messages`) && new URL(response.url()).searchParams.get("cursor") && response.status() === 200);
	await page.getByRole("button", { name: "Next", exact: true }).click();
	const remaining = (await (await lastPage).json()).messages;
	check(remaining.length > 0, "Expected a final page to test deletion.");
	for (const item of remaining) {
		const removed = await page.request.delete(origin + `/api/v1/environments/${current.environment.id}/messages/${encodeURIComponent(item.ID)}`, { headers: { Origin: origin } });
		check(removed.status() === 204, "Could not remove a synthetic capture.");
	}
	await page.getByRole("button", { name: "New activity · Refresh" }).click();
	await page.getByText("No records remain on this page. Use Previous to return.").waitFor();
	check(await page.getByRole("button", { name: "View connection guide" }).count() === 0, "An empty later page offered the first-use connection guide.");
	await page.getByRole("button", { name: "Previous", exact: true }).click();
	await rows.nth(49).waitFor();
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark" });
	const back = page.getByRole("button", { name: "Back to captures" });
	if (await back.isVisible()) await back.click();
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
	check(layout.scroll <= layout.width && layout.dir === "rtl" && layout.theme === "dark", "Mobile Arabic dark pagination layout failed.");
	await page.screenshot({ path: "../scoped-cursor-evidence/mobile-rtl-dark.png" });
	check(errors.length === 0, "The cursor workflow produced a browser exception.");
	return { result: "PASS", checks: ["all three capture channels", "new capture during paging", "previous navigation", "combined search continuation", "empty later page recovery", "environment isolation", "mobile Arabic dark"] };
}
