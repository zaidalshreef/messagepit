/* Run only against the disposable open workspace on 8060/1860. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(origin === "http://127.0.0.1:8060", "Use only the disposable SMS workspace.");
	const errors = [];
	page.on("pageerror", (error) => errors.push(error.message));
	const api = async (method, target, data) => {
		const response = await page.request.fetch(origin + target, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic setup failed (${response.status()}).`);
		const text = await response.text();
		return text ? JSON.parse(text) : null;
	};
	const group = await api("POST", "/api/v1/groups", { name: `SMS layout fixture ${Date.now()}` });
	const project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "SMS layout" });
	const environment = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
	const body = "رمز التحقق: 123456\n  السطر الثاني  مع مسافات\n" + "longtest".repeat(70) + "\n<script>window.syntheticSMSExecuted=true</script>";
	const sent = await page.request.post("http://127.0.0.1:1860/2010-04-01/Accounts/ACsynthetic/Messages.json", { headers: { "X-DevLab-Environment": environment.id }, form: { From: "+15550001111", To: "+15552223333", Body: body } });
	check(sent.status() === 201 && (await sent.json()).body === body, "The test SMS was not captured intact.");
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.emulateMedia({ colorScheme: "light" });
	await page.goto(origin + `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(environment.id)}`);
	const english = page.getByRole("button", { name: "Switch to English" });
	if (await english.isVisible()) await english.click();
	await page.getByRole("button", { name: "SMS", exact: true }).click();
	await page.getByRole("button", { name: /رمز التحقق/ }).click();
	const detail = page.locator("#project-capture-detail");
	const message = detail.locator("pre, .devlab-sms-body").filter({ hasText: "رمز التحقق" });
	await message.waitFor();
	check(await message.count() === 1 && await message.textContent() === body, "SMS detail changed the message content.");
	const style = await message.evaluate((node) => ({ whiteSpace: getComputedStyle(node).whiteSpace, direction: getComputedStyle(node).direction }));
	check(style.whiteSpace === "pre-wrap" && style.direction === "rtl", "SMS detail does not preserve whitespace and reading direction.");
	check(await detail.locator("script").count() === 0 && !(await page.evaluate(() => window.syntheticSMSExecuted)), "SMS content executed as markup.");
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark" });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
	check(layout.scroll <= layout.width && layout.dir === "rtl" && layout.theme === "dark", "Mobile SMS detail overflowed in Arabic dark mode.");
	await message.evaluate((node) => node.scrollIntoView({ block: "start" }));
	await page.screenshot({ path: "../sms-body-fidelity-evidence/sms-mobile-rtl-dark.png" });
	check(errors.length === 0, "The SMS detail produced a browser exception.");
	return { result: "PASS", checks: ["multiline and repeated whitespace", "safe rendering", "Arabic reading direction", "long text at mobile width"] };
}
