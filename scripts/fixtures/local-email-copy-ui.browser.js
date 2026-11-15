/* Run only against the disposable local-account workspace on 127.0.0.1:8086/8186. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = "http://127.0.0.1:8086";
	const captureOrigin = "http://127.0.0.1:8186";
	check(new URL(page.url()).origin === origin, "Use only the disposable local-copy workspace.");
	const errors = [];
	page.on("pageerror", (error) => errors.push(error.message));
	await page.context().clearCookies();
	await page.goto(origin + "/auth/login");
	await page.evaluate(() => localStorage.clear());
	const login = async (target, username, password) => {
		await target.goto(origin + "/auth/login");
		await target.getByLabel("Username", { exact: true }).fill(username);
		await target.getByLabel("Password", { exact: true }).fill(password);
		await target.getByRole("button", { name: "Sign in", exact: true }).click();
		await target.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
	};
	await login(page, "admin", "synthetic-copy-admin-password");
	const api = async (method, path, data, expected = 200) => {
		const response = await page.request.fetch(origin + path, { method, data, headers: { Origin: origin } });
		check(response.status() === expected, `${method} ${path} returned ${response.status()}, expected ${expected}`);
		const body = await response.text();
		return body && response.ok() ? JSON.parse(body) : null;
	};
	const suffix = Date.now().toString(36);
	const viewerName = `copy-viewer-${suffix}`;
	await api("POST", "/api/v1/local-users", { username: viewerName, password: "synthetic-copy-viewer-password" }, 201);
	const group = await api("POST", "/api/v1/groups", { name: `Copy fixture ${suffix}` }, 201);
	await api("POST", `/api/v1/groups/${group.id}/members`, { subject: viewerName }, 204);
	const project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: `Copy project ${suffix}` }, 201);
	await api("POST", `/api/v1/projects/${project.id}/members`, { subject: viewerName, role: "viewer" }, 204);
	const environment = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0].id;
	const other = (await api("POST", `/api/v1/projects/${project.id}/environments`, { name: "Other copy environment" }, 201)).id;
	const secret = (await api("POST", `/api/v1/environments/${environment}/tokens`, { name: "Synthetic copy sender", role: "developer", ttl_seconds: 3600 }, 201)).secret;
	const authorization = "Basic " + Buffer.from("api:" + secret).toString("base64");
	const subjects = [`Original copy fixture ${suffix}`, `Second copy fixture ${suffix}`];
	for (const subject of subjects) {
		const response = await page.request.post(captureOrigin + "/v3/example.test/messages", {
			headers: { Authorization: authorization },
			multipart: { from: "sender@example.test", to: "original@example.test", bcc: "hidden@example.test", subject, text: "Synthetic old address and code 123456" },
		});
		check(response.status() === 200, `Synthetic capture failed (${response.status()}).`);
	}
	const list = (await api("GET", `/api/v1/environments/${environment}/messages`)).messages;
	const originals = subjects.map((subject) => list.find((item) => item.Subject === subject)?.ID);
	check(originals.every(Boolean), "Synthetic original messages are missing.");
	const workspace = `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(environment)}`;
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.emulateMedia({ colorScheme: "light", reducedMotion: "reduce" });
	await page.goto(origin + workspace);
	const panel = page.locator("#project-capture-detail");
	const selectOriginal = async (index) => {
		const ordered = (await api("GET", `/api/v1/environments/${environment}/messages`)).messages;
		const position = ordered.findIndex((item) => item.ID === originals[index]);
		check(position >= 0, "The original capture is missing from the scoped list.");
		await page.locator("#project-capture-list .list-group-item").nth(position).click();
		await panel.getByRole("heading", { name: subjects[index], exact: true }).waitFor();
	};
	const openForm = async () => {
		await panel.getByText("Create local copy", { exact: true }).click();
		await panel.getByLabel("New local envelope recipients, one per line").waitFor();
	};
	const recipient = () => panel.getByLabel("New local envelope recipients, one per line");
	const submit = () => panel.getByRole("button", { name: "Create copy", exact: true });
	const endpoint = `**/api/v1/environments/${environment}/messages/${originals[0]}/copies`;
	await selectOriginal(0);
	check(await panel.getByText("New local envelope recipients", { exact: true }).count() === 0, "A non-copy showed an invented envelope.");
	await openForm();
	check(await recipient().inputValue() === "", "The form prefilled recipients.");
	await panel.getByText("No email, HTTP callback or Web Push notification is sent. A copy does not satisfy correlation assertions.").waitFor();
	await recipient().fill("not-an-address");
	await submit().click();
	await panel.getByRole("status").getByText("Check the envelope recipients and try again.").waitFor();
	check(await recipient().inputValue() === "not-an-address", "Rejected input was discarded.");
	await recipient().fill("New.One@example.test\nother@example.test");
	const copyResponse = page.waitForResponse((response) => response.url().endsWith(`/messages/${originals[0]}/copies`) && response.request().method() === "POST");
	await submit().click();
	const created = await copyResponse;
	check(created.status() === 201, `Local copy returned ${created.status()}.`);
	const copyID = (await created.json()).id;
	await page.getByRole("status").getByText("Local copy created. The new capture is open.").waitFor();
	const copyDetail = await api("GET", `/api/v1/environments/${environment}/messages/${copyID}`);
	check(copyDetail.LocalCopyRecipients?.join(",") === "New.One@example.test,other@example.test", "The new envelope was not retained separately.");
	await panel.getByText("The original recipient information remains unchanged in this copy.").waitFor();
	const originalTo = panel.locator("dl.devlab-email-metadata > div").filter({ has: page.getByText("To", { exact: true }) }).locator("dd");
	check((await originalTo.innerText()).includes("original@example.test"), "The original To information was replaced.");
	const originalBcc = panel.locator("dl.devlab-email-metadata > div").filter({ has: page.getByText("Bcc", { exact: true }) }).locator("dd");
	check((await originalBcc.innerText()).includes("hidden@example.test"), "The original Bcc information was replaced.");
	const newEnvelope = panel.locator("dl.devlab-email-metadata > div").filter({ has: page.getByText("New local envelope recipients", { exact: true }) });
	check(await newEnvelope.locator("bdi[dir=ltr]").count() === 2, "New recipients were not bidi-isolated separately.");
	await api("GET", `/api/v1/environments/${other}/messages/${copyID}`, undefined, 404);
	await page.getByRole("button", { name: /Refresh/ }).click();
	await page.locator("#project-capture-list .list-group-item").nth(2).waitFor();
	await selectOriginal(0);
	await openForm();
	await recipient().fill("retry@example.test");
	await page.route(endpoint, (route) => route.abort("failed"));
	await submit().click();
	await panel.getByRole("status").getByText("Could not confirm the copy. Check the inbox before trying again; another attempt creates another copy.").waitFor();
	await page.unroute(endpoint);
	await page.route(endpoint, (route) => route.fulfill({ status: 201, contentType: "application/json", body: "{}" }));
	await submit().click();
	await panel.getByRole("status").getByText("Could not confirm the copy. Check the inbox before trying again; another attempt creates another copy.").waitFor();
	await page.unroute(endpoint);
	await page.route(endpoint, (route) => route.fulfill({ status: 409, body: "changed" }));
	await submit().click();
	await panel.getByRole("status").getByText("This email changed before the copy was created. Refresh the inbox and try again.").waitFor();
	await page.unroute(endpoint);
	let release;
	const delayed = new Promise((resolve) => { release = resolve; });
	await page.route(endpoint, async (route) => { await delayed; try { await route.fulfill({ status: 201, contentType: "application/json", body: '{"id":"late-copy"}' }); } catch { /* Selection changes can cancel this request. */ } });
	await submit().click();
	check(await panel.getByRole("button", { name: "Creating copy…" }).isDisabled(), "Pending submission was not disabled.");
	await selectOriginal(1);
	release();
	await page.unroute(endpoint);
	check(await panel.getByRole("heading", { name: subjects[1], exact: true }).isVisible(), "A stale response changed the selected message.");
	const interrupted = "An interrupted copy request may have completed. Check this environment's inbox before trying again; another attempt creates another copy.";
	await page.getByRole("status").getByText(interrupted).waitFor();
	await selectOriginal(0);
	await openForm();
	await recipient().fill("switch@example.test");
	let releaseEnvironment;
	const delayedEnvironment = new Promise((resolve) => { releaseEnvironment = resolve; });
	await page.route(endpoint, async (route) => { await delayedEnvironment; try { await route.fulfill({ status: 201, contentType: "application/json", body: '{"id":"late-environment-copy"}' }); } catch { /* Selection changes can cancel this request. */ } });
	await submit().click();
	await page.getByRole("button", { name: "Change", exact: true }).click();
	await page.locator("#inbox-environment").selectOption(other);
	releaseEnvironment();
	await page.unroute(endpoint);
	check(await page.locator("#inbox-environment").inputValue() === other, "A stale response changed the selected environment.");
	check(await panel.getByText("Local copy created. The new capture is open.").count() === 0, "A stale response reported success in another environment.");
	check(await page.getByText(interrupted).count() === 0, "An interrupted-request warning leaked into a different environment.");
	const viewerContext = await page.context().browser().newContext();
	try {
		const viewer = await viewerContext.newPage();
		await login(viewer, viewerName, "synthetic-copy-viewer-password");
		await viewer.goto(origin + workspace);
		const ordered = (await api("GET", `/api/v1/environments/${environment}/messages`)).messages;
		const position = ordered.findIndex((item) => item.ID === originals[0]);
		check(position >= 0, "The original capture is unavailable to the viewer fixture.");
		await viewer.locator("#project-capture-list .list-group-item").nth(position).click();
		await viewer.locator("#project-capture-detail").getByRole("heading", { name: subjects[0], exact: true }).waitFor();
		check(await viewer.getByText("Create local copy", { exact: true }).count() === 0, "A viewer saw the write action.");
	} finally { await viewerContext.close(); }
	await page.locator("#inbox-environment").selectOption(environment);
	await page.getByRole("status").getByText(interrupted).waitFor();
	await page.getByRole("button", { name: "I checked the inbox", exact: true }).click();
	check(await page.getByText(interrupted).count() === 0, "The checked warning was not dismissed.");
	await selectOriginal(0);
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark", reducedMotion: "reduce" });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	await panel.getByText("إنشاء نسخة محلية", { exact: true }).click();
	check(await panel.getByLabel("مستلمو الغلاف المحلي الجدد، عنوان واحد في كل سطر").isVisible(), "The Arabic field label is missing.");
	await panel.getByText("لا تُرسل رسالة بريد أو طلب استدعاء HTTP أو إشعار Web Push. ولا تحقق النسخة تأكيدات ربط الاختبار.").waitFor();
	const sizing = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
	check(sizing.scroll <= sizing.width && sizing.dir === "rtl" && sizing.theme === "dark", "Arabic local-copy view overflows or lost dark mode.");
	check(errors.length === 0, `Unexpected browser errors: ${errors.join(", ")}`);
	return { result: "PASS", checks: ["local capture and separate bidi envelope", "original To and Bcc preserved", "validation and recovery", "ambiguous response", "late message and environment responses", "viewer action hidden", "cross-environment denial", "Arabic RTL dark mobile"] };
}
