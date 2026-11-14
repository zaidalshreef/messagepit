/* Run only in the disposable workspace created by the matching verifier. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(origin === "http://127.0.0.1:18061", "Use only the disposable timeline workspace.");
	const errors = [];
	page.on("pageerror", (error) => errors.push(error.message));
	await page.setViewportSize({ width: 1440, height: 1000 });
	await page.emulateMedia({ colorScheme: "light" });
	const api = async (method, path, data) => {
		const response = await page.request.fetch(origin + path, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic management request returned ${response.status()}.`);
		const text = await response.text();
		return text ? JSON.parse(text) : null;
	};
	const group = await api("POST", "/api/v1/groups", { name: "Timeline browser fixture" });
	const envs = [];
	for (const name of ["Timeline project", "Other project"]) {
		const project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name });
		const environment = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
		envs.push({ project, environment });
	}
	const env = envs[0].environment.id;
	const other = envs[1].environment.id;
	const correlation = "timeline-browser-run";
	const headers = (environment) => ({ "X-DevLab-Environment": environment, "X-MessagePit-Correlation-ID": correlation });
	async function sendSMS(marker, environment = env) {
		const response = await page.request.post("http://127.0.0.1:18261/2010-04-01/Accounts/ACsynthetic/Messages.json", {
			headers: headers(environment), form: { From: "+15550001111", To: "+15552223333", Body: marker },
		});
		check(response.status() === 201, "Synthetic SMS capture failed.");
		return (await response.json()).sid;
	}
	const expected = new Set();
	for (let i = 0; i < 55; i++) expected.add("sms/" + await sendSMS(`Timeline SMS ${i}`));
	const email = await page.request.post("http://127.0.0.1:18161/v3/mail/send", {
		headers: headers(env), data: { from: { email: "sender@example.test" }, subject: "Timeline email", personalizations: [{ to: [{ email: "recipient@example.test" }] }], content: [{ type: "text/plain", value: "Synthetic email" }] },
	});
	check(email.status() === 202, "Synthetic email capture failed.");
	const hook = await page.request.post("http://127.0.0.1:18361/timeline-hook", { headers: headers(env), data: "Synthetic webhook" });
	check(hook.ok(), "Synthetic webhook capture failed.");
	await sendSMS("other-environment-private", other);
	const base = `/api/v1/environments/${env}/correlations/${correlation}/timeline`;
	const allBefore = await api("GET", base + "?start=0&limit=50");
	const tailBefore = await api("GET", base + "?start=50&limit=50");
	for (const item of [...allBefore.records, ...tailBefore.records]) expected.add(`${item.kind}/${item.id}`);
	check(expected.size === 57, "Synthetic capture setup did not create 57 distinct records.");
	const otherPage = await api("GET", `/api/v1/environments/${other}/correlations/${correlation}/timeline?cursor=&limit=50`);
	check(otherPage.records.length === 1 && otherPage.records[0].snippet === "other-environment-private", "Other environment fixture is incorrect.");
	await page.goto(origin + `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(envs[0].project.id)}&environment=${encodeURIComponent(env)}`);
	const english = page.getByRole("button", { name: "Switch to English" });
	if (await english.isVisible()) await english.click();
	await page.getByText("Live updates on").waitFor();
	await page.getByRole("button", { name: "Test run", exact: true }).click();
	await page.getByRole("textbox", { name: "Search captured data" }).fill(correlation);
	const timelineResponse = () => page.waitForResponse((response) => {
		const url = new URL(response.url());
		return url.pathname === base && url.searchParams.has("cursor") && response.status() === 200;
	});
	let pending = timelineResponse();
	await page.getByRole("button", { name: "Search", exact: true }).click();
	const first = await (await pending).json();
	check(first.records.length === 50 && first.next_cursor, "First timeline cursor page is incomplete.");
	const rows = page.locator("#project-capture-list button.list-group-item");
	await rows.nth(49).waitFor();
	check(!(await rows.allTextContents()).some((text) => text.includes("other-environment-private")), "Timeline crossed environments.");
	await rows.first().click();
	await page.locator('#project-capture-list button.list-group-item[aria-pressed="true"]').waitFor();
	const added = await sendSMS("timeline-new-activity");
	const anchor = first.records[first.records.length - 1];
	const removed = await page.request.delete(origin + `/api/v1/environments/${env}/${anchor.kind}/${encodeURIComponent(anchor.id)}`, { headers: { Origin: origin } });
	check(removed.status() === 204, "Could not delete the synthetic anchor.");
	await page.getByRole("button", { name: "New activity · Refresh" }).waitFor();
	check(await page.getByRole("status").filter({ hasText: "New activity available. Refresh to view it." }).count() === 1, "Activity was not announced as a status.");
	pending = timelineResponse();
	await page.getByRole("button", { name: "Next", exact: true }).click();
	const second = await (await pending).json();
	const seen = new Set(first.records.map((item) => `${item.kind}/${item.id}`));
	for (const item of second.records) {
		const key = `${item.kind}/${item.id}`;
		check(expected.has(key) && !seen.has(key) && item.id !== added, "Continuation repeated, skipped scope or included newer activity.");
		seen.add(key);
	}
	check(seen.size === expected.size && !second.next_cursor, "Continuation did not return all original records.");
	await page.getByRole("button", { name: "New activity · Refresh" }).waitFor();
	pending = timelineResponse();
	await page.getByRole("button", { name: "New activity · Refresh" }).click();
	const refreshed = await (await pending).json();
	check(refreshed.records.some((item) => item.id === added), "Refresh did not return to new activity.");
	check(await page.getByRole("button", { name: "Previous", exact: true }).isDisabled(), "Refresh did not reset the page.");
	const failure = (route) => route.fulfill({ status: 404, body: "Not found" });
	const timelineRoute = (url) => url.pathname === base;
	await page.route(timelineRoute, failure);
	await page.getByRole("button", { name: "Refresh", exact: true }).click();
	await page.getByRole("alert").filter({ hasText: "Unable to load captured data." }).waitFor();
	check(await rows.count() === 0, "A failed timeline request retained stale records.");
	await page.unroute(timelineRoute, failure);
	pending = timelineResponse();
	await page.getByRole("button", { name: "Refresh", exact: true }).click();
	await pending;
	await page.getByRole("button", { name: "Next", exact: true }).focus();
	pending = timelineResponse();
	await page.keyboard.press("Enter");
	await pending;
	check(await page.getByRole("button", { name: "Previous", exact: true }).isEnabled(), "Keyboard navigation did not advance.");
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark" });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
	check(layout.scroll <= layout.width && layout.dir === "rtl" && layout.theme === "dark", "Mobile Arabic dark timeline overflowed or lost its appearance.");
	await page.getByText("قد تتغير النتائج أثناء التصفح. حدّث لعرض النشاط الجديد.").waitFor();
	check(errors.length === 0, "The timeline workflow produced a browser exception.");
	return { result: "PASS", checks: ["three channels", "project isolation", "cursor and deleted anchor", "activity refresh", "failure recovery", "keyboard", "Arabic dark mobile"] };
}
