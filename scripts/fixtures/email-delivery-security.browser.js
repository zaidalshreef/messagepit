/* Run only against disposable local-account 8071/8171 or standalone 8072/8172 workspaces. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(["http://127.0.0.1:8071", "http://127.0.0.1:8072"].includes(origin), "Use only a disposable delivery-settings workspace.");
	const scoped = origin.endsWith(":8071");
	const captureOrigin = scoped ? "http://127.0.0.1:8171" : "http://127.0.0.1:8172";
	const errors = [];
	page.on("pageerror", (error) => errors.push(error.message));
	await page.context().clearCookies();
	await page.goto(origin + (scoped ? "/auth/login" : "/mailbox"));
	await page.evaluate(() => localStorage.clear());
	if (scoped) {
		await page.goto(origin + "/auth/login");
		await page.getByLabel("Username", { exact: true }).fill("admin");
		await page.getByLabel("Password", { exact: true }).fill("synthetic-delivery-admin-password");
		await page.getByRole("button", { name: "Sign in", exact: true }).click();
		await page.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
	}
	const api = async (method, path, data, expected = 200) => {
		const response = await page.request.fetch(origin + path, { method, data, headers: { Origin: origin } });
		check(response.status() === expected, `Synthetic ${method} returned ${response.status()}, expected ${expected}.`);
		const body = await response.text();
		return response.ok() && body ? JSON.parse(body) : null;
	};
	const suffix = Date.now().toString(36);
	let group, project, environment, other, secret = "synthetic-delivery-api-key";
	if (scoped) {
		group = await api("POST", "/api/v1/groups", { name: `Delivery fixture ${suffix}` }, 201);
		project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: `Delivery project ${suffix}` }, 201);
		environment = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0].id;
		other = (await api("POST", `/api/v1/projects/${project.id}/environments`, { name: "Other delivery scope" }, 201)).id;
		secret = (await api("POST", `/api/v1/environments/${environment}/tokens`, { name: "Synthetic delivery sender", role: "developer", ttl_seconds: 3600 }, 201)).secret;
	}
	const authorization = "Basic " + Buffer.from("api:" + secret).toString("base64");
	const common = { from: "sender@example.test", to: "recipient@example.test", text: "Synthetic body" };
	const subjects = {
		all: `Requested settings ${suffix}`,
		partial: `Partial settings ${suffix}`,
		none: `Unspecified settings ${suffix}`,
		ambiguous: `Ambiguous settings ${suffix}`,
	};
	for (const [key, options] of [
		["all", { "o:require-tls": "yes", "o:skip-verification": "no", "o:dkim": "true" }],
		["partial", { "o:skip-verification": "yes" }],
		["none", {}],
	]) {
		const response = await page.request.post(captureOrigin + "/v3/example.test/messages", { headers: { Authorization: authorization }, multipart: { ...common, subject: subjects[key], ...options } });
		check(response.status() === 200, `Synthetic ${key} capture failed (${response.status()}).`);
	}
	const mime = `From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: ${subjects.ambiguous}\r\nX-Mailgun-Require-Tls: yes\r\nX-Mailgun-Require-Tls: no\r\nContent-Type: text/plain\r\n\r\nSynthetic body`;
	const ambiguous = await page.request.post(captureOrigin + "/v3/example.test/messages.mime", { headers: { Authorization: authorization }, multipart: {
		to: "recipient@example.test", message: { name: "synthetic.eml", mimeType: "message/rfc822", buffer: Buffer.from(mime) },
	} });
	check(ambiguous.status() === 200, `Synthetic ambiguous capture failed (${ambiguous.status()}).`);
	const listPath = scoped ? `/api/v1/environments/${environment}/messages` : "/api/v1/messages";
	const messages = (await api("GET", listPath)).messages;
	const ids = Object.fromEntries(Object.entries(subjects).map(([key, subject]) => [key, messages.find((item) => item.Subject === subject)?.ID]));
	check(Object.values(ids).every(Boolean), "Synthetic messages are missing from the list.");
	const detailPath = (id) => scoped ? `/api/v1/environments/${environment}/messages/${id}` : `/api/v1/message/${id}`;
	const all = await api("GET", detailPath(ids.all));
	check(all.DeliverySecurity?.require_tls === true && all.DeliverySecurity?.skip_tls_verification === false && all.DeliverySecurity?.dkim === true, "Requested values were not captured as distinct booleans.");
	const partial = await api("GET", detailPath(ids.partial));
	check(partial.DeliverySecurity?.skip_tls_verification === true && !("require_tls" in partial.DeliverySecurity) && !("dkim" in partial.DeliverySecurity), "Partial request did not retain unspecified values.");
	const none = await api("GET", detailPath(ids.none));
	check(!none.DeliverySecurity && !none.DeliverySecurityUnavailable, "Unspecified request was not empty.");
	const uncertain = await api("GET", detailPath(ids.ambiguous));
	check(uncertain.DeliverySecurityUnavailable === true && !uncertain.DeliverySecurity, "Ambiguous request was not marked unavailable.");
	if (scoped) await api("GET", `/api/v1/environments/${other}/messages/${ids.all}`, undefined, 404);
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.emulateMedia({ colorScheme: "light", reducedMotion: "reduce" });
	const workspace = scoped ? `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(environment)}` : "/mailbox";
	await page.goto(origin + workspace);
	const open = async (key) => {
		if (!scoped) await page.goto(origin + "/mailbox");
		await page.getByRole(scoped ? "button" : "link", { name: new RegExp(subjects[key]) }).click();
		await page.locator(scoped ? "#project-capture-detail" : "#message-view").getByText(subjects[key], { exact: true }).first().waitFor();
		if (key !== "none") await page.getByRole("region", { name: "Requested delivery settings" }).waitFor();
	};
	const panel = () => page.getByRole("region", { name: "Requested delivery settings" });
	const value = (label) => panel().locator("dl > div").filter({ hasText: label }).locator("dd");
	await open("all");
	await panel().getByText("These are application requests only. They do not confirm delivery over TLS, certificate verification, or DKIM signing.").waitFor();
	check(await value("Require TLS:").innerText() === "Requested", "True TLS was not shown as requested.");
	check(await value("Skip TLS certificate verification:").innerText() === "Not requested", "False skip-verification was reversed.");
	check(await value("DKIM signing:").innerText() === "Requested", "True signing was not shown as requested.");
	check(await value("Skip TLS certificate verification:").evaluate((node) => node.classList.contains("fw-semibold")), "Explicit false lacks its visual distinction.");
	if (!scoped) {
		await page.getByRole("button", { name: "Release message" }).click();
		const modal = page.locator("#ReleaseModal");
		await modal.getByRole("alert").getByText("Release is unavailable because the configured relay cannot guarantee this message's requested delivery settings.").waitFor();
		check(await modal.getByRole("button", { name: "Release", exact: true }).isDisabled(), "A known delivery request could be released.");
		await modal.getByRole("button", { name: "Cancel" }).click();
		await modal.waitFor({ state: "hidden" });
	}
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	let arabic = page.getByRole("region", { name: "إعدادات التسليم المطلوبة" });
	const arabicValue = (label) => arabic.locator("dl > div").filter({ hasText: label }).locator("dd");
	check(await arabicValue("تخطي التحقق من شهادة TLS:").innerText() === "غير مطلوب", "Arabic false skip-verification was reversed.");
	await page.getByRole("button", { name: "Switch to English" }).click();
	await open("partial");
	check(await value("Require TLS:").innerText() === "Not specified", "Missing TLS became false.");
	check(await value("Skip TLS certificate verification:").innerText() === "Requested", "True skip-verification was reversed.");
	check(await value("DKIM signing:").innerText() === "Not specified", "Missing signing became false.");
	check(!(await value("Require TLS:").evaluate((node) => node.classList.contains("fw-semibold"))), "An unspecified value looks explicit.");
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	arabic = page.getByRole("region", { name: "إعدادات التسليم المطلوبة" });
	check(await arabicValue("اشتراط TLS:").innerText() === "غير محدد", "Arabic unspecified TLS became false.");
	check(await arabicValue("تخطي التحقق من شهادة TLS:").innerText() === "مطلوب", "Arabic true skip-verification was reversed.");
	await page.getByRole("button", { name: "Switch to English" }).click();
	await open("none");
	check(await panel().count() === 0, "A message with no delivery settings showed an empty panel.");
	if (!scoped) {
		await page.getByRole("button", { name: "Release message" }).click();
		const modal = page.locator("#ReleaseModal");
		await modal.waitFor({ state: "visible" });
		check(await modal.getByRole("alert").count() === 0, "Missing metadata was treated as a release prohibition.");
		check(await modal.getByRole("button", { name: "Release", exact: true }).isEnabled(), "Missing metadata prevented release review.");
		const recipient = modal.getByRole("combobox", { name: "Type a value" });
		await recipient.fill("extra-recipient@example.test");
		await recipient.press("Enter");
		await modal.locator(".tags-badge").filter({ hasText: "extra-recipient@example.test" }).waitFor();
		check(await modal.getByRole("button", { name: "Release", exact: true }).isEnabled(), "Adding a synthetic recipient broke ordinary release review.");
		await modal.getByRole("button", { name: "Cancel" }).click();
		await modal.waitFor({ state: "hidden" });
	}
	await open("ambiguous");
	await panel().getByText("The requested delivery settings could not be interpreted for this message.").waitFor();
	check(await panel().locator("dl").count() === 0, "Unavailable settings revealed individual values.");
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark", reducedMotion: "reduce" });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	arabic = page.getByRole("region", { name: "إعدادات التسليم المطلوبة" });
	await arabic.getByText("تعذّر تفسير إعدادات التسليم المطلوبة لهذه الرسالة.").waitFor();
	check(await arabic.locator("dl").count() === 0, "Arabic unavailable settings revealed individual values.");
	if (!scoped) {
		await page.getByRole("button", { name: "Release message" }).click();
		const modal = page.locator("#ReleaseModal");
		await modal.getByRole("alert").getByText("لا يمكن إعادة إرسال هذه الرسالة لأن وسيط الإرسال المُعدّ لا يضمن إعدادات التسليم المطلوبة لها.").waitFor();
		check(await modal.getByRole("button", { name: "Release", exact: true }).isDisabled(), "Unavailable settings could be released.");
		await modal.getByRole("button", { name: "Cancel" }).click();
		await modal.waitFor({ state: "hidden" });
	}
	const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
	check(layout.scroll <= layout.width && layout.dir === "rtl" && layout.theme === "dark", "Arabic delivery settings overflow or use the wrong theme.");
	check(errors.length === 0, `Unexpected browser errors: ${errors.join(", ")}`);
	return { result: "PASS", mode: scoped ? "local-account" : "standalone", checks: ["true false and unspecified", "skip-verification semantics", "ambiguous suppression", ...(scoped ? ["cross-environment denial"] : ["release safeguard and ordinary message review"]), "Arabic RTL dark mobile"] };
}
