/* Run only against disposable open or standalone workspaces on 8091/8092. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(["http://127.0.0.1:8091", "http://127.0.0.1:8092"].includes(origin), "Use only a disposable scheduled-email workspace.");
	const standalone = origin.endsWith(":8092");
	const errors = [];
	page.on("pageerror", (error) => errors.push(error.message));
	const api = async (method, path, data) => {
		const response = await page.request.fetch(origin + path, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic management request returned ${response.status()}.`);
		const text = await response.text();
		return text ? JSON.parse(text) : null;
	};
	let group, project, environment;
	if (!standalone) {
		group = await api("POST", "/api/v1/groups", { name: "Scheduled batch fixture" });
		check(group?.id, "Synthetic group was not created.");
		project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "Scheduled batch project" });
		check(project?.id, "Synthetic project was not created.");
		const environments = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments;
		check(environments?.[0]?.id, "Synthetic environment was not created.");
		environment = environments[0].id;
	}
	const queuePath = standalone ? "/api/v1/scheduled-emails" : `/api/v1/environments/${environment}/scheduled-emails`;
	const batchPath = standalone ? "/api/v1/scheduled-email-batches" : `/api/v1/environments/${environment}/scheduled-email-batches`;
	const batchID = "synthetic-batch-01";
	const due = (minutes) => new Date(Date.now() + minutes * 60000).toISOString();
	let rows = [
		{ id: "single", subject: "Individual message", due_at: due(90), count: 1, attempts: 0 },
		{ id: "first", subject: "First batch entry", due_at: due(120), count: 2, attempts: 0, batch_id: batchID },
		{ id: "second", subject: "Second batch entry", due_at: due(180), count: 1, attempts: 0, batch_id: batchID },
	];
	const writes = [];
	let forcedStatus = 0, holdNext = false, releaseList, observedList, holdPatch, releasePatch, observedPatch;
	await page.route(`**${queuePath}`, async (route) => {
		const snapshot = JSON.parse(JSON.stringify(rows));
		if (holdNext) {
			holdNext = false;
			observedList();
			await new Promise((resolve) => { releaseList = resolve; });
		}
		await route.fulfill({ status: 200, json: { scheduled: snapshot } });
	});
	await page.route(`**${queuePath}/*`, async (route) => {
		check(route.request().method() === "DELETE", "Unexpected individual queue request.");
		const id = decodeURIComponent(new URL(route.request().url()).pathname.split("/").pop());
		rows = rows.filter((item) => item.id !== id);
		await route.fulfill({ status: 204 });
	});
	await page.route(`**${batchPath}/*`, async (route) => {
		check(route.request().method() === "PATCH", "Unexpected batch request.");
		const id = decodeURIComponent(new URL(route.request().url()).pathname.split("/").pop());
		const body = route.request().postDataJSON();
		writes.push({ id, body });
		if (holdPatch) { observedPatch(); await holdPatch; }
		if (forcedStatus) return route.fulfill({ status: forcedStatus });
		const current = rows.find((item) => item.batch_id === id)?.batch_status || "";
		if (body.expected_status !== current) return route.fulfill({ status: 409 });
		rows = rows.map((item) => item.batch_id === id ? { ...item, batch_status: body.status } : item);
		await route.fulfill({ status: 204 });
	});
	await page.addInitScript(() => {
		const original = window.setInterval;
		window.setInterval = (callback, delay, ...args) => original(callback, delay === 5000 ? 100 : delay, ...args);
	});
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.emulateMedia({ colorScheme: "light", reducedMotion: "reduce" });
	const workspace = standalone ? "/" : `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(environment)}`;
	await page.goto(origin + workspace);
	await page.getByRole("button", { name: "Scheduled emails", exact: true }).click();
	const queue = page.locator('section[aria-labelledby="scheduled-email-title"]');
	await queue.getByText("First batch entry", { exact: true }).waitFor();
	const batch = queue.locator("details").filter({ hasText: batchID });
	check(await batch.count() === 1 && await batch.getByText("Second batch entry", { exact: true }).isVisible(), "Batch entries were not grouped.");
	check(await queue.getByText("Individual message", { exact: true }).isVisible(), "Ungrouped email disappeared.");
	check((await batch.locator("summary").innerText()).includes("Scheduled entries: 2"), "Batch count is incorrect.");
	await batch.locator("summary").focus();
	await page.keyboard.press("Enter");
	check(!(await batch.getByText("First batch entry", { exact: true }).isVisible()), "Batch did not collapse with the keyboard.");
	await page.keyboard.press("Enter");
	check(await batch.getByText("First batch entry", { exact: true }).isVisible(), "Batch did not expand with the keyboard.");
	let observed;
	const staleList = new Promise((resolve) => { observed = resolve; });
	observedList = observed;
	holdNext = true;
	await Promise.race([staleList, new Promise((_, reject) => setTimeout(() => reject(new Error("Periodic refresh was not observed.")), 3000))]);
	const patchObserved = new Promise((resolve) => { observedPatch = resolve; });
	holdPatch = new Promise((resolve) => { releasePatch = resolve; });
	await batch.getByRole("button", { name: `Pause batch: ${batchID}` }).click();
	await patchObserved;
	check(await batch.getByRole("button", { name: `Pause batch: ${batchID}` }).isDisabled() && await batch.getByRole("button", { name: `Cancel batch: ${batchID}` }).isDisabled(), "Pending batch change did not disable controls.");
	releasePatch();
	holdPatch = null;
	await batch.getByRole("button", { name: `Resume batch: ${batchID}` }).waitFor();
	check(writes.at(-1)?.id === batchID && writes.at(-1).body.expected_status === "" && writes.at(-1).body.status === "pause", "Pause request was incorrect.");
	check(await batch.getByRole("button", { name: `Resume batch: ${batchID}` }).evaluate((button) => document.activeElement === button), "Focus did not move to resume.");
	releaseList();
	await page.waitForTimeout(250);
	check(await batch.getByRole("button", { name: `Resume batch: ${batchID}` }).isVisible(), "A stale refresh restored the old batch state.");
	const pastDue = due(-5);
	rows = rows.map((item) => item.batch_id === batchID ? { ...item, due_at: pastDue } : item);
	await queue.getByRole("button", { name: "Refresh" }).click();
	await page.waitForFunction((value) => [...document.querySelectorAll('time')].some((item) => item.dateTime === value), pastDue);
	await batch.getByRole("button", { name: `Resume batch: ${batchID}` }).click();
	await batch.getByRole("button", { name: `Pause batch: ${batchID}` }).waitFor();
	check(writes.at(-1).body.expected_status === "pause" && writes.at(-1).body.status === "", "Resume request did not use the paused state.");
	rows = rows.map((item) => item.batch_id === batchID ? { ...item, due_at: due(120) } : item);
	await queue.getByRole("button", { name: "Refresh" }).click();
	await batch.getByRole("button", { name: `Cancel batch: ${batchID}` }).click();
	let keep = batch.getByRole("button", { name: "Keep", exact: true });
	check(await keep.evaluate((button) => document.activeElement === button), "Batch confirmation lost keyboard focus.");
	await keep.click();
	check(await batch.getByRole("button", { name: `Cancel batch: ${batchID}` }).evaluate((button) => document.activeElement === button), "Keeping the batch lost focus.");
	await batch.getByRole("button", { name: `Cancel batch: ${batchID}` }).click();
	await batch.getByRole("button", { name: "Cancel batch", exact: true }).click();
	await batch.getByRole("button", { name: `Undo cancellation for batch: ${batchID}` }).waitFor();
	check(writes.at(-1).body.expected_status === "" && writes.at(-1).body.status === "cancel", "Cancellation request was incorrect.");
	check(await batch.getByText("First batch entry", { exact: true }).isVisible(), "Canceled batch was removed before its due time.");
	await batch.getByRole("button", { name: `Undo cancellation for batch: ${batchID}` }).click();
	await batch.getByRole("button", { name: `Pause batch: ${batchID}` }).waitFor();
	check(writes.at(-1).body.expected_status === "cancel" && writes.at(-1).body.status === "", "Undo request was incorrect.");
	forcedStatus = 409;
	await batch.getByRole("button", { name: `Pause batch: ${batchID}` }).click();
	await queue.getByRole("alert").getByText("This batch changed or can no longer be modified. Refresh the list.").waitFor();
	await page.waitForTimeout(300);
	check(await queue.getByRole("alert").getByText("This batch changed or can no longer be modified. Refresh the list.").isVisible(), "A quiet refresh hid the batch conflict.");
	forcedStatus = 429;
	await batch.getByRole("button", { name: `Pause batch: ${batchID}` }).click();
	await queue.getByRole("alert").getByText("Too many batches are paused or canceled. Resume a batch and try again.").waitFor();
	forcedStatus = 0;
	rows = rows.map((item) => item.batch_id === batchID ? { ...item, batch_status: "pause" } : item);
	await queue.getByRole("button", { name: "Refresh" }).click();
	await batch.getByRole("button", { name: `Resume batch: ${batchID}` }).waitFor();
	await batch.getByRole("button", { name: "Cancel scheduled email: First batch entry" }).click();
	await batch.getByRole("button", { name: "Cancel email", exact: true }).click();
	await batch.getByText("First batch entry", { exact: true }).waitFor({ state: "detached" });
	check(await batch.getByText("First batch entry", { exact: true }).count() === 0, "Individual batch entry was not canceled.");
	check(await batch.getByText("Second batch entry", { exact: true }).isVisible(), "Individual cancellation removed the batch.");
	rows = rows.map((item) => item.batch_id === batchID ? { ...item, batch_status: "unexpected" } : item);
	await queue.getByRole("button", { name: "Refresh" }).click();
	await batch.getByText("Batch status unavailable", { exact: true }).waitFor();
	check(await batch.getByRole("button", { name: /Pause batch|Resume batch|Cancel batch|Undo cancellation/ }).count() === 0, "Unknown batch status exposed a state-changing action.");
	if (!standalone) {
		const viewer = await page.context().browser().newContext();
		try {
			await viewer.route("**/api/v1/me", (route) => route.fulfill({ status: 200, json: { issuer: "synthetic", subject: "viewer", admin: false } }));
			await viewer.route(`**/api/v1/projects/${project.id}/members`, (route) => route.fulfill({ status: 200, json: { members: [{ issuer: "synthetic", subject: "viewer", role: "viewer" }] } }));
			await viewer.route(`**${queuePath}`, (route) => route.fulfill({ status: 200, json: { scheduled: rows } }));
			const target = await viewer.newPage();
			await target.goto(origin + workspace);
			await target.getByRole("button", { name: "Scheduled emails", exact: true }).click();
			const readOnly = target.getByRole("region", { name: "Scheduled emails", exact: true });
			await readOnly.getByText("Second batch entry", { exact: true }).waitFor();
			check(await readOnly.getByRole("button", { name: /Pause batch|Resume batch|Cancel batch|Cancel scheduled email/ }).count() === 0, "Viewer was shown write controls.");
		} finally { await viewer.close(); }
	}
	await page.evaluate(() => window.MIMDevLabTheme.set("dark"));
	await page.setViewportSize({ width: 320, height: 900 });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	const arabicBatch = queue.getByText("دفعة مجدولة", { exact: true });
	try { await arabicBatch.waitFor({ timeout: 3000 }); } catch {
		throw new Error(`Arabic batch is missing: ${JSON.stringify({ text: await queue.innerText(), language: await page.evaluate(() => document.documentElement.lang) })}`);
	}
	const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.dataset.bsTheme }));
	check(layout.scroll <= layout.width && layout.dir === "rtl" && layout.theme === "dark", "Arabic dark queue overflows or has the wrong direction.");
	check(errors.length === 0, `Unexpected page error: ${errors.join(", ")}`);
	return { result: "PASS", mode: standalone ? "standalone" : "open", checks: ["grouping", "keyboard and focus", "pause/resume/cancel/undo", "pending controls", "stale refresh and conflict", "unknown status", "individual cancellation", ...(!standalone ? ["viewer controls"] : []), "Arabic dark mobile"] };
}
