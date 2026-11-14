/* Run only against disposable workspaces on 8077, 8078 or 8079. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	const initial = new URL(page.url());
	const destination = new URL(initial.searchParams.get("return_to") || initial.href, origin);
	const evidence = destination.searchParams.get("fixture") === "variable-container" ? "../mime-variable-container-evidence" : "../smtp-recipient-variables-evidence";
	check(["http://127.0.0.1:8077", "http://127.0.0.1:8078", "http://127.0.0.1:8079"].includes(origin), "Use only a disposable SMTP workspace.");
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
		check(response.ok(), `Synthetic lookup returned ${response.status()}.`);
		return response.json();
	};
	let base = "/api/v1", workspace = "/";
	if (!standalone) {
		let group = "__messagepit_legacy_group__", project = "__messagepit_legacy_project__", environment = "__messagepit_legacy_environment__";
		if (local) {
			group = (await api("/api/v1/groups")).groups.find((entry) => entry.name === "Scheduled SMTP fixture")?.id;
			check(group, "Fixture group missing.");
			project = (await api(`/api/v1/groups/${group}/projects`)).projects.find((entry) => entry.name === "SMTP project")?.id;
			check(project, "Fixture project missing.");
			environment = (await api(`/api/v1/projects/${project}/environments`)).environments[0].id;
		}
		base = `/api/v1/environments/${environment}`;
		workspace = `/projects?group=${encodeURIComponent(group)}&project=${encodeURIComponent(project)}&environment=${encodeURIComponent(environment)}`;
	}
	const records = (await api(base + "/messages")).messages;
	const pending = (await api(base + "/scheduled-emails")).scheduled;
	check(records.length === 2 && records.some((item) => item.Subject === "Welcome Alice") && records.some((item) => item.Subject === "Welcome Badr"), "Immediate personalized captures are missing.");
	check(pending.length === 1 && pending[0].subject === "Welcome Carol" && pending[0].count === 2, "The other recipients were not queued together.");
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.emulateMedia({ colorScheme: "light", reducedMotion: "reduce" });
	await page.goto(origin + workspace);
	await page.getByRole("button", { name: "Scheduled emails", exact: true }).click();
	const queue = page.locator('section[aria-labelledby="scheduled-email-title"]');
	await queue.getByText("Welcome Carol", { exact: true }).waitFor();
	check(await queue.getByText("Messages: 2").isVisible(), "Queue count is incorrect.");
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark", reducedMotion: "reduce" });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	await queue.getByRole("heading", { name: "الرسائل المجدولة" }).waitFor();
	const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
	check(layout.scroll <= layout.width && layout.dir === "rtl" && layout.theme === "dark", "Arabic dark mobile layout is incorrect.");
	await queue.scrollIntoViewIfNeeded();
	await page.screenshot({ path: `${evidence}/${mode}-mobile.png` });
	await page.getByRole("button", { name: "Switch to English" }).click();
	await queue.getByRole("button", { name: "Cancel scheduled email: Welcome Carol" }).click();
	await queue.getByRole("button", { name: "Cancel email", exact: true }).click();
	await queue.getByRole("heading", { name: "No scheduled emails" }).waitFor();
	if (standalone) {
		await page.goto(origin + "/mailbox");
		await page.getByRole("link", { name: /Welcome Alice/ }).click();
		await page.waitForURL((url) => url.pathname.startsWith("/view/"));
		await page.locator("#message-page").getByText("Welcome Alice", { exact: true }).waitFor();
	} else {
		await page.goto(origin + workspace);
		await page.getByRole("button", { name: /Welcome Alice/ }).click();
		const detail = page.locator("#project-capture-detail");
		await detail.getByRole("heading", { name: "Welcome Alice", exact: true }).waitFor();
		await detail.getByRole("button", { name: "Plain text", exact: true }).click();
		await detail.getByText("Hello Alice", { exact: true }).waitFor();
		check(await detail.getByText("badr@example.test").count() === 0, "Other recipient appeared in the details.");
	}
	const metadata = page.locator(".devlab-capture-metadata");
	await metadata.getByText("browseralice", { exact: true }).first().waitFor();
	await metadata.getByText("<img src=x onerror=alert(1)>", { exact: true }).waitFor();
	check(await metadata.getByText("browserbadr", { exact: true }).count() === 0, "Another recipient's metadata appeared.");
	check(await metadata.locator("img").count() === 0, "Application metadata was interpreted as markup.");
	check((await api(base + "/scheduled-emails")).scheduled.length === 0, "Cancellation did not remove pending work.");
	check(errors.length === 0, `Browser exception: ${errors.join(", ")}`);
	return { result: "PASS", mode, checks: ["personalized inbox and metadata", "safe rendering", "pending recipients", "cancel", "Arabic dark mobile"] };
}
