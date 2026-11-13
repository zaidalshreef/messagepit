/* Run only against the disposable AI workspace on 8076/8176. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(origin === "http://127.0.0.1:8076", "Use only the disposable AI output workspace.");
	const errors = [];
	page.on("pageerror", (error) => errors.push(error.message));
	const api = async (method, path, data) => {
		const response = await page.request.fetch(origin + path, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic setup failed (${response.status()}).`);
		return response.json();
	};
	const group = await api("POST", "/api/v1/groups", { name: `AI output ${Date.now()}` });
	const project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "Synthetic AI output" });
	const environment = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
	const response = await page.request.post("http://127.0.0.1:8176/v3/mail/send", {
		headers: { "X-DevLab-Environment": environment.id },
		data: { from: { email: "sender@example.test" }, subject: "AI output test", personalizations: [{ to: [{ email: "recipient@example.test" }] }], content: [{ type: "text/plain", value: "synthetic AI output test" }] },
	});
	check(response.status() === 202, "Synthetic email was not captured.");
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.emulateMedia({ colorScheme: "light" });
	await page.goto(origin + `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(environment.id)}`);
	const english = page.getByRole("button", { name: "Switch to English" });
	if (await english.isVisible()) await english.click();
	await page.getByRole("button", { name: /AI output test/ }).click();
	const detail = page.locator("#project-capture-detail");
	await detail.getByRole("heading", { name: "AI output test" }).waitFor();
	await detail.locator("#ai-provider").selectOption("default");
	await detail.locator("#ai-model").selectOption("synthetic-model");
	for (const action of ["Summarize with AI", "Suggest test ideas"]) {
		await detail.getByRole("button", { name: action }).click();
		await detail.getByText("Unable to get a response from the selected AI service.", { exact: true }).waitFor();
		check((await detail.getByText("synthetic-oversized-output-", { exact: false }).count()) === 0, "Oversized provider content appeared in the interface.");
		check((await detail.getByText("Synthetic retry result", { exact: true }).count()) === 0, "A previous result remained after a provider failure.");
		await detail.getByRole("button", { name: action }).click();
		await detail.getByText("Synthetic retry result", { exact: true }).waitFor();
		check((await detail.getByText("Unable to get a response from the selected AI service.", { exact: true }).count()) === 0, "The failure remained after a successful retry.");
	}
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark" });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
	check(layout.scroll <= layout.width && layout.dir === "rtl" && layout.theme === "dark", "AI result overflows in Arabic dark mode.");
	await detail.getByText("Synthetic retry result", { exact: true }).scrollIntoViewIfNeeded();
	await page.screenshot({ path: "../ai-output-limit-evidence/mobile.png" });
	check(errors.length === 0, "AI output handling raised a browser exception.");
	return { result: "PASS", checks: ["safe failures", "summary retry", "test ideas retry", "Arabic dark mobile"] };
}
