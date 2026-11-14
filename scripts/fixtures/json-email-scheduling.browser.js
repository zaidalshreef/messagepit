/* Run only in the disposable open workspace created by its wrapper. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(origin === "http://127.0.0.1:8077", "Use only the disposable JSON scheduling workspace.");
	const errors = [];
	page.on("pageerror", (error) => errors.push(error.message));
	const api = async (method, path, data) => {
		const response = await page.request.fetch(origin + path, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic management request returned ${response.status()}.`);
		const text = await response.text();
		return text ? JSON.parse(text) : null;
	};
	const group = await api("POST", "/api/v1/groups", { name: "JSON scheduling browser" });
	const project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "Scheduled project" });
	const otherProject = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "Other project" });
	const environment = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
	const other = (await api("GET", `/api/v1/projects/${otherProject.id}/environments`)).environments[0];
	const now = Math.floor(Date.now() / 1000);
	const response = await page.request.post("http://127.0.0.1:8177/v3/mail/send", {
		headers: { "X-DevLab-Environment": environment.id, "Content-Type": "application/json" },
		data: { from: { email: "sender@example.test" }, subject: "Shared subject", content: [{ type: "text/plain", value: "Synthetic private body" }], send_at: now + 300, personalizations: [
			{ to: [{ email: "one@example.test" }, { email: "two@example.test" }], subject: "JSON scheduled batch" },
			{ to: [{ email: "immediate@example.test" }], subject: "JSON immediate", send_at: now - 60 },
			{ to: [{ email: "later@example.test" }], subject: "JSON cancel", send_at: now + 600 },
		] },
	});
	check(response.status() === 202, "Mixed JSON schedule was not accepted.");
	const base = `/api/v1/environments/${environment.id}`;
	check((await api("GET", base + "/messages")).messages.length === 1, "Immediate capture was not visible.");
	check((await api("GET", `/api/v1/environments/${other.id}/scheduled-emails`)).scheduled.length === 0, "Scheduled work crossed environments.");
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.emulateMedia({ colorScheme: "light", reducedMotion: "reduce" });
	await page.goto(origin + `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(environment.id)}`);
	await page.getByRole("button", { name: "Scheduled emails", exact: true }).click();
	const queue = page.locator('section[aria-labelledby="scheduled-email-title"]');
	await queue.getByText("JSON scheduled batch", { exact: true }).waitFor();
	check(await queue.getByText("JSON cancel", { exact: true }).isVisible(), "A scheduled group was missing.");
	check(!(await queue.innerText()).includes("Synthetic private body"), "Queue exposed captured content.");
	await page.screenshot({ path: "../json-email-scheduling-evidence/browser-desktop.png" });
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark", reducedMotion: "reduce" });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	await queue.getByRole("heading", { name: "الرسائل المجدولة" }).waitFor();
	const clipped = await queue.evaluate((card) => {
		const bounds = card.getBoundingClientRect();
		return [...card.querySelectorAll(".devlab-scheduled-row strong, .devlab-scheduled-row time, .devlab-scheduled-row code")].some((node) => {
			const range = document.createRange(); range.selectNodeContents(node);
			return [...range.getClientRects()].some((rect) => rect.left < bounds.left - 1 || rect.right > bounds.right + 1);
		});
	});
	check(!clipped, "Scheduled email text is clipped on mobile.");
	await queue.scrollIntoViewIfNeeded();
	await page.screenshot({ path: "../json-email-scheduling-evidence/browser-mobile.png" });
	await page.getByRole("button", { name: "Switch to English" }).click();
	await queue.getByRole("button", { name: "Cancel scheduled email: JSON cancel" }).click();
	await queue.getByRole("button", { name: "Cancel email", exact: true }).click();
	await queue.getByText("JSON cancel", { exact: true }).waitFor({ state: "detached" });
	const pending = (await api("GET", base + "/scheduled-emails")).scheduled;
	check(pending.length === 1 && pending[0].subject === "JSON scheduled batch" && pending[0].count === 2, "Queue cancellation or grouping was incorrect.");
	check(errors.length === 0, `Browser exception: ${errors.join(", ")}`);
	return { result: "PASS", checks: ["mixed JSON schedule", "shared queue", "group cancellation", "scope", "Arabic dark mobile"] };
}
