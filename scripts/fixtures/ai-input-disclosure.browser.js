/* Run only against the disposable open workspace on 8075/8175. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(origin === "http://127.0.0.1:8075", "Use only the disposable AI input workspace.");
	const errors = [];
	page.on("pageerror", (error) => errors.push(error.message));
	const api = async (method, target, data) => {
		const response = await page.request.fetch(origin + target, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic setup failed (${response.status()}).`);
		return response.json();
	};
	const group = await api("POST", "/api/v1/groups", { name: `AI input ${Date.now()}` });
	const project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "Synthetic AI input" });
	const environment = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
	for (const [subject, body] of [
		["Long AI capture", "synthetic capacity payload " + "x".repeat(17000)],
		["Short AI capture", "synthetic capacity payload short"],
	]) {
		const sent = await page.request.post("http://127.0.0.1:8175/v3/mail/send", {
			headers: { "X-DevLab-Environment": environment.id },
			data: { from: { email: "sender@example.test" }, subject, personalizations: [{ to: [{ email: "recipient@example.test" }] }], content: [{ type: "text/plain", value: body }] },
		});
		check(sent.status() === 202, "The synthetic message was not accepted.");
	}
	await page.setViewportSize({ width: 1440, height: 950 });
	await page.emulateMedia({ colorScheme: "light" });
	await page.goto(origin + `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(environment.id)}`);
	const english = page.getByRole("button", { name: "Switch to English" });
	if (await english.isVisible()) await english.click();
	const detail = page.locator("#project-capture-detail");
	const failures = [];
	const notice = "Only part of this capture was sent to the AI. The result may miss details.";
	const chooseModel = async () => {
		await detail.locator("#ai-provider").selectOption("default");
		await detail.locator("#ai-model").selectOption("synthetic-model");
	};
	await page.getByRole("button", { name: /Long AI capture/ }).click();
	await detail.getByRole("heading", { name: "Long AI capture" }).waitFor();
	await chooseModel();
	if (!(await detail.getByText("Long captures are limited to the first 16 KiB of selected content.", { exact: true }).isVisible())) failures.push("The input limit was not explained before sending.");
	await detail.getByRole("button", { name: "Summarize with AI" }).click();
	await detail.getByText("Synthetic AI result", { exact: true }).waitFor();
	if (!(await detail.getByText(notice, { exact: true }).isVisible())) failures.push("The long summary did not disclose truncated input.");
	await page.getByRole("button", { name: /Short AI capture/ }).click();
	await detail.getByRole("heading", { name: "Short AI capture" }).waitFor();
	check((await detail.getByText(notice, { exact: true }).count()) === 0, "The previous notice remained on a different capture.");
	await chooseModel();
	await detail.getByRole("button", { name: "Suggest test ideas" }).click();
	await detail.getByText("Synthetic AI result", { exact: true }).waitFor();
	check((await detail.getByText(notice, { exact: true }).count()) === 0, "A short capture was reported as truncated.");
	await page.getByRole("button", { name: /Long AI capture/ }).click();
	await detail.getByRole("heading", { name: "Long AI capture" }).waitFor();
	await chooseModel();
	await detail.getByRole("button", { name: "Suggest test ideas" }).click();
	await detail.getByText("Synthetic AI result", { exact: true }).waitFor();
	if (!(await detail.getByText(notice, { exact: true }).isVisible())) failures.push("The long test ideas did not disclose truncated input.");
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark" });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
	check(layout.scroll <= layout.width && layout.dir === "rtl" && layout.theme === "dark", "Arabic dark mobile layout failed.");
	if (!(await detail.getByText("أُرسل جزء فقط من هذا الالتقاط إلى الذكاء الاصطناعي، وقد تفتقد النتيجة بعض التفاصيل.", { exact: true }).isVisible())) failures.push("The truncation notice was not localized.");
	if (failures.length === 0) await detail.getByText("أُرسل جزء فقط من هذا الالتقاط إلى الذكاء الاصطناعي، وقد تفتقد النتيجة بعض التفاصيل.", { exact: true }).scrollIntoViewIfNeeded();
	await page.screenshot({ path: "../ai-input-disclosure-evidence/mobile.png" });
	check(errors.length === 0, "AI input inspection raised a browser exception.");
	if (failures.length) throw new Error(failures.join(" "));
	return { result: "PASS", checks: ["before-send limit", "summary and test-idea disclosure", "capture switch", "short input", "Arabic dark mobile"] };
}
