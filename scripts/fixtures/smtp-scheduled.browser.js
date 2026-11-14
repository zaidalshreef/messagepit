/* Run only against disposable workspaces on 8077, 8078 or 8079. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(["http://127.0.0.1:8077", "http://127.0.0.1:8078", "http://127.0.0.1:8079"].includes(origin), "Use only the disposable scheduled SMTP fixture.");
	const local = origin.endsWith(":8078"), standalone = origin.endsWith(":8079");
	const mode = standalone ? "standalone" : local ? "local" : "open";
	const errors = [];
	page.on("pageerror", (error) => errors.push(error.message));
	if (local) {
		await page.goto(origin + "/auth/login");
		await page.getByLabel("Username").fill("admin");
		await page.getByLabel("Password").fill("synthetic-scheduled-smtp-admin-password");
		await page.getByRole("button", { name: "Sign in" }).click();
		await page.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
	}
	const api = async (path) => {
		const response = await page.request.get(origin + path);
		check(response.ok(), `Synthetic queue read returned ${response.status()}.`);
		return response.json();
	};
	let base = "/api/v1", workspace = "/";
	if (!standalone) {
		let group = "__messagepit_legacy_group__", project = "__messagepit_legacy_project__", environment = "__messagepit_legacy_environment__";
		if (local) {
			const groups = (await api("/api/v1/groups")).groups;
			group = groups.find((entry) => entry.name === "Scheduled SMTP fixture")?.id;
			check(group, "Scheduled SMTP group missing.");
			const projects = (await api(`/api/v1/groups/${group}/projects`)).projects;
			project = projects.find((entry) => entry.name === "SMTP project")?.id;
			check(project, "Scheduled SMTP project missing.");
			environment = (await api(`/api/v1/projects/${project}/environments`)).environments[0].id;
		}
		base = `/api/v1/environments/${environment}`;
		workspace = `/projects?group=${encodeURIComponent(group)}&project=${encodeURIComponent(project)}&environment=${encodeURIComponent(environment)}`;
	}
	check((await api(base + "/messages")).messages.length === 0, "Scheduled SMTP appeared in the inbox early.");
	const pending = (await api(base + "/scheduled-emails")).scheduled;
	check(pending.length === 1 && [1, 2].includes(pending[0].count), "Expected one queued SMTP job.");
	const evidence = pending[0].count === 2 ? "../smtp-api-scheduling-evidence" : "../smtp-scheduled-capture-evidence";
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.emulateMedia({ colorScheme: "light", reducedMotion: "reduce" });
	await page.goto(origin + workspace);
	await page.getByRole("button", { name: "Scheduled emails", exact: true }).click();
	const queue = page.locator('section[aria-labelledby="scheduled-email-title"]');
	await queue.getByText("Scheduled SMTP browser", { exact: true }).waitFor();
	check(await queue.getByText(`Messages: ${pending[0].count}`).isVisible(), "Queued recipient count is incorrect.");
	check(await queue.getByText("These test messages will appear in the inbox at their scheduled time. No email is delivered.").isVisible(), "Local simulation notice missing.");
	await page.screenshot({ path: `${evidence}/${mode}-desktop.png` });
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark", reducedMotion: "reduce" });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	await queue.getByRole("heading", { name: "الرسائل المجدولة" }).waitFor();
	const clipped = await queue.evaluate((card) => {
		const bounds = card.getBoundingClientRect();
		return [...card.querySelectorAll(".devlab-scheduled-row strong, .devlab-scheduled-row time, .devlab-scheduled-row code")].some((node) => {
			const range = document.createRange();
			range.selectNodeContents(node);
			return [...range.getClientRects()].some((rect) => rect.left < bounds.left - 1 || rect.right > bounds.right + 1);
		});
	});
	check(!clipped, "Scheduled SMTP text is clipped on mobile.");
	await queue.scrollIntoViewIfNeeded();
	await page.screenshot({ path: `${evidence}/${mode}-mobile.png` });
	await page.getByRole("button", { name: "Switch to English" }).click();
	await queue.getByRole("button", { name: "Cancel scheduled email: Scheduled SMTP browser" }).click();
	await queue.getByRole("button", { name: "Cancel email", exact: true }).click();
	await queue.getByRole("heading", { name: "No scheduled emails" }).waitFor();
	check((await api(base + "/scheduled-emails")).scheduled.length === 0, "Cancellation did not remove the SMTP job.");
	check(errors.length === 0, `Browser exception: ${errors.join(", ")}`);
	return { result: "PASS", mode, checks: ["actual SMTP queue", "no early inbox capture", "cancel", "Arabic dark mobile"] };
}
