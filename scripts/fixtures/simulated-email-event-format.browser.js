/* Run only against the disposable open-workspace fixture on 127.0.0.1:8088/8188. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = "http://127.0.0.1:8088";
	check(new URL(page.url()).origin === origin, "Use only the disposable email-event workspace.");
	await page.evaluate(() => { localStorage.removeItem("mim-devlab-locale"); localStorage.removeItem("theme"); });
	const pageErrors = [];
	page.on("pageerror", (error) => pageErrors.push(error.message));
	const call = async (method, path, data, expected = 200) => {
		const response = await page.request.fetch(origin + path, { method, data, headers: { Origin: origin } });
		check(response.status() === expected, `${method} ${path} returned ${response.status()}, expected ${expected}.`);
		const body = await response.text();
		return body ? JSON.parse(body) : null;
	};
	const group = await call("POST", "/api/v1/groups", { name: `Synthetic event format ${Date.now()}` }, 201);
	const project = await call("POST", `/api/v1/groups/${group.id}/projects`, { name: "Format test project" }, 201);
	const environment = (await call("GET", `/api/v1/projects/${project.id}/environments`)).environments[0].id;
	const sent = await page.request.post("http://127.0.0.1:8188/v3/mail/send", {
		headers: { "X-DevLab-Environment": environment },
		data: { from: { email: "sender@example.test" }, subject: "Synthetic event format", content: [{ type: "text/plain", value: "Synthetic body" }], personalizations: [{ to: [{ email: "reader@example.test" }] }] },
	});
	check(sent.status() === 202, `Synthetic capture returned ${sent.status()}.`);
	const captures = (await call("GET", `/api/v1/environments/${environment}/messages`)).messages;
	check(captures.length === 1, "Synthetic capture missing.");
	const endpoint = `**/api/v1/environments/${environment}/messages/${captures[0].ID}/simulate-events`;
	const requests = [];
	let responseStatus = 202;
	let release;
	let hold = null;
	await page.route(endpoint, async (route) => {
		requests.push(route.request().postDataJSON());
		if (hold) await hold;
		await route.fulfill({ status: responseStatus, contentType: "application/json", body: responseStatus === 202 ? '{"id":"synthetic-event"}' : '{}' });
	});
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.goto(origin + `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(environment)}`);
	await page.getByRole("button", { name: /Synthetic event format/ }).click();
	const simulation = page.locator("details").filter({ has: page.locator("#email-events-format") });
	await simulation.locator("summary").click();
	const format = simulation.getByLabel("Event format");
	const scenario = simulation.getByLabel("Delivery scenario");
	const url = simulation.getByLabel("Approved receiver URL");
	const button = simulation.getByRole("button", { name: "Queue simulation", exact: true });
	check(await format.inputValue() === "array", "The original array format is not the default.");
	await scenario.selectOption("open");
	await url.fill("http://127.0.0.1:9/synthetic-receiver");
	await button.click();
	await simulation.getByText("Simulation queued. Check callback activity for the receiver's response.").waitFor();
	check(requests.length === 1 && requests[0].scenario === "open" && !("event_format" in requests[0]), "Default array request changed.");
	await simulation.getByLabel("Recipient for this simulation").focus();
	await page.keyboard.press("Tab");
	check(await format.evaluate((element) => document.activeElement === element), "Keyboard focus did not reach the format control.");
	await format.selectOption("object");
	check(await scenario.inputValue() === "open", "An available scenario was not retained.");
	check((await scenario.locator("option").evaluateAll((items) => items.map((item) => item.value))).join(",") === "delivered,bounce,open,click,spamreport,unsubscribe,group_resubscribe", "Object scenarios do not match their supported values.");
	await simulation.getByText("The single-object event is unsigned.", { exact: false }).waitFor();
	await simulation.getByText("Device and location details are simulated.", { exact: false }).waitFor();
	await scenario.selectOption("click");
	const link = simulation.getByLabel("Test link (optional)");
	await link.waitFor();
	await button.click();
	await page.waitForFunction(() => document.querySelector('#email-events-format')?.disabled === false);
	check(requests.length === 2 && requests[1].event_format === "object" && requests[1].scenario === "click" && !("link_url" in requests[1]), "Default object click payload is incorrect.");
	await link.fill("https://example.test/click?item=1");
	hold = new Promise((resolve) => { release = resolve; });
	await button.click();
	check(await format.isDisabled() && await scenario.isDisabled() && await url.isDisabled() && await link.isDisabled(), "Pending request did not disable its controls.");
	release();
	hold = null;
	await page.waitForFunction(() => document.querySelector('#email-events-format')?.disabled === false);
	check(requests.length === 3 && requests[2].event_format === "object" && requests[2].scenario === "click" && requests[2].link_url === "https://example.test/click?item=1", "Object click payload lost the test link.");
	await format.selectOption("array");
	check(await scenario.inputValue() === "click", "Switching format lost an available scenario.");
	await button.click();
	await page.waitForFunction(() => document.querySelector('#email-events-format')?.disabled === false);
	check(requests.length === 4 && requests[3].scenario === "click" && requests[3].link_url === "https://example.test/click?item=1" && !("event_format" in requests[3]), "Array click payload lost the test link.");
	await scenario.selectOption("group_unsubscribe");
	await format.selectOption("object");
	check(await scenario.inputValue() === "delivered", "An unavailable scenario was not changed to delivery.");
	await scenario.selectOption("group_resubscribe");
	check((await scenario.locator('option[value="group_resubscribe"]').textContent()).trim() === "Resubscribed", "Object resubscription label is incorrect.");
	await button.click();
	await page.waitForFunction(() => document.querySelector('#email-events-format')?.disabled === false);
	check(requests.length === 5 && requests[4].scenario === "group_resubscribe" && requests[4].event_format === "object" && !("link_url" in requests[4]), "Non-click payload included a stale test link.");
	responseStatus = 403;
	await button.click();
	await simulation.getByText("This receiver is not approved for email events in this environment.").waitFor();
	responseStatus = 409;
	await button.click();
	await simulation.getByText("This email changed before the simulation was queued. Refresh it and try again.").waitFor();
	await format.selectOption("array");
	check(await scenario.inputValue() === "group_resubscribe" && await scenario.locator("option").count() > 2, "Switching back lost the scenario or array choices.");
	check((await scenario.locator('option[value="group_resubscribe"]').textContent()).trim() === "Group resubscribed", "Array resubscription label changed.");
	await page.evaluate(() => window.MIMDevLabTheme.set("dark"));
	await page.setViewportSize({ width: 320, height: 900 });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	await simulation.getByLabel("صيغة الحدث").selectOption("object");
	await simulation.getByText("تفاصيل الجهاز والموقع محاكاة.", { exact: false }).waitFor();
	await simulation.getByLabel("سيناريو التسليم").selectOption("click");
	await simulation.getByLabel("رابط الاختبار (اختياري)").waitFor();
	const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.dataset.bsTheme }));
	check(layout.scroll <= layout.width && layout.dir === "rtl" && layout.theme === "dark", "Arabic dark mobile form has incorrect layout or theme.");
	check(pageErrors.length === 0, `Unexpected page error: ${pageErrors.join("; ")}`);
	return { result: "PASS", checks: ["default array", "keyboard focus", "object scenarios", "default and custom click links", "pending and error", "Arabic RTL dark mobile"] };
}
