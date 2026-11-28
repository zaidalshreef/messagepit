/* Run only against disposable workspaces on 8077/8177/8277/8377 or 8078/8178/8278/8378. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(["http://127.0.0.1:8077", "http://127.0.0.1:8078"].includes(origin), "Use only a disposable workspace.");
	const open = origin.endsWith(":8077");
	const suffix = open ? "77" : "78";
	const errors = [];
	page.on("pageerror", (error) => errors.push(error.message));
	if (!open) {
		await page.goto(origin + "/auth/login");
		const english = page.getByRole("button", { name: "Switch to English" });
		if (await english.isVisible()) await english.click();
		await page.getByLabel("Username").fill("admin");
		await page.getByLabel("Password").fill("synthetic-mailgun-admin-password");
		await page.getByRole("button", { name: "Sign in", exact: true }).click();
		await page.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
	}
	const api = async (method, path, data) => {
		const response = await page.request.fetch(origin + path, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic setup failed (${response.status()}).`);
		return response.json();
	};
	const group = await api("POST", "/api/v1/groups", { name: `Connection fixture ${Date.now()}` });
	const project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "Connection project" });
	const other = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "Other project" });
	const environment = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
	const otherEnvironment = (await api("GET", `/api/v1/projects/${other.id}/environments`)).environments[0];
	const headers = {};
	if (open) headers["X-DevLab-Environment"] = environment.id;
	else headers.Authorization = `Bearer ${(await api("POST", `/api/v1/environments/${environment.id}/tokens`, { name: "Connection fixture", role: "developer", ttl_seconds: 3600 })).secret}`;
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.emulateMedia({ colorScheme: "light", reducedMotion: "reduce" });
	await page.goto(`${origin}/settings/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(environment.id)}#integration`);
	const english = page.getByRole("button", { name: "Switch to English" });
	if (await english.isVisible()) await english.click();
	const guide = page.locator("#integration .devlab-connection-guide");
	await guide.getByRole("heading", { name: "Email", exact: true }).waitFor({ timeout: 5000 });
	for (const heading of ["SMS", "Webhooks", "Read captures"]) await guide.getByRole("heading", { name: heading, exact: true }).waitFor();
	const forbidden = /mailgun|postmark|senaei|senaie|laravel|compass|oursms|twilio|sendgrid|symfony|mim applications|صناعي|لارافل|تطبيقات الوزارة/i;
	check(!forbidden.test(await guide.innerText()), "The connection guide contains an application or provider name.");
	check(await guide.getByText("Email and SMS are captured for testing; they are not delivered.").isVisible(), "Capture-only behavior is not explained.");
	check((await guide.getByLabel("Environment ID", { exact: true }).inputValue()) === environment.id, "The selected environment was lost.");
	const email = guide.getByRole("region", { name: "Email", exact: true });
	await email.getByText("X-PM-Metadata-scenario: test-run", { exact: true }).waitFor();
	check(await email.getByText("These headers remain in the captured raw email.").isVisible(), "SMTP metadata guidance did not explain raw headers.");
	check(await email.getByText("X-PM-Tag: release-check").isVisible(), "SMTP tag guidance is missing.");
	const emailAPI = email.locator("details").filter({ has: page.getByText("HTTP API", { exact: true }) });
	await emailAPI.locator("summary").focus();
	await page.keyboard.press("Enter");
	check(await emailAPI.evaluate((node) => node.open), "Email API details did not open by keyboard.");
	const emailPath = await emailAPI.getByText("/v3/mail/send", { exact: true }).innerText();
	const emailBody = JSON.parse(await emailAPI.locator("pre").innerText());
	const emailResponse = await page.request.post(`http://127.0.0.1:81${suffix}${emailPath}`, { headers, data: emailBody });
	check(emailResponse.status() === 202, "The displayed email example did not capture a message.");
	const sms = guide.getByRole("region", { name: "SMS", exact: true });
	const smsExample = sms.locator("details");
	await smsExample.locator("summary").click();
	const smsPath = await sms.getByText("/msgs/sms", { exact: true }).innerText();
	const smsBody = JSON.parse(await smsExample.locator("pre").innerText());
	const smsResponse = await page.request.post(`http://127.0.0.1:82${suffix}${smsPath}`, { headers, data: smsBody });
	check(smsResponse.status() === 202, "The displayed SMS example did not capture a message.");
	const hookResponse = await page.request.post(`http://127.0.0.1:83${suffix}/synthetic-event`, { headers, data: { event: "sample" } });
	check(hookResponse.status() === 200, "The webhook listener did not capture the synthetic request.");
	for (const [kind, expected] of [["messages", 1], ["sms", 1], ["webhooks", 1]]) {
		check((await api("GET", `/api/v1/environments/${environment.id}/${kind}`)).messages.length === expected, `${kind} was not captured in the selected environment.`);
		check((await api("GET", `/api/v1/environments/${otherEnvironment.id}/${kind}`)).messages.length === 0, `${kind} crossed environments.`);
	}
	const aboutButton = page.getByRole("button", { name: "About MIM DevLab", exact: true });
	if (await aboutButton.isVisible()) {
		await aboutButton.click();
		const about = page.locator("#AppInfoModal");
		await about.waitFor({ state: "visible" });
		check(await about.getByRole("link", { name: "the original open-source project" }).isVisible(), "Open-source credit is missing.");
		check(!/mailpit|messagepit/i.test(await about.innerText()), "The About dialog displays an old product name.");
		await about.getByRole("button", { name: "Close" }).first().click();
		await about.waitFor({ state: "hidden" });
	}
	await guide.evaluate((node) => node.scrollIntoView({ block: "start" }));
	await page.screenshot({ path: `../generic-connection-evidence/${open ? "open" : "local"}-desktop.png` });
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark", reducedMotion: "reduce" });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	await guide.getByRole("heading", { name: "البريد الإلكتروني", exact: true }).waitFor();
	await guide.getByText("تبقى هذه الترويسات في البريد الخام المستقبَل.").waitFor();
	check(!forbidden.test(await guide.innerText()), "The Arabic guide contains an application or provider name.");
	const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
	check(layout.scroll <= layout.width && layout.dir === "rtl" && layout.theme === "dark", "The Arabic connection guide overflows or has the wrong theme.");
	await guide.getByRole("heading", { name: "البريد الإلكتروني", exact: true }).scrollIntoViewIfNeeded();
	await page.screenshot({ path: `../generic-connection-evidence/${open ? "open" : "local"}-mobile.png` });
	check(errors.length === 0, `Connection guide raised a browser exception: ${errors.join(", ")}`);
	return { result: "PASS", mode: open ? "open" : "local-account", checks: ["neutral guidance", "email, SMS and webhook capture", "environment isolation", "keyboard", "Arabic dark mobile"] };
}
