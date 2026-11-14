/* Run only against the disposable local-account workspace on 127.0.0.1:8067. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = "http://127.0.0.1:8067";
	check(new URL(page.url()).origin === origin, "Use only the disposable credentials workspace.");
	await page.context().clearCookies();
	await page.addInitScript(() => { window.confirm = () => true; });
	await page.goto(origin + "/auth/login");
	await page.evaluate(() => localStorage.clear());
	await page.goto(origin + "/auth/login");
	await page.getByLabel("Username", { exact: true }).fill("admin");
	await page.getByLabel("Password", { exact: true }).fill("synthetic-credentials-admin-password");
	await page.getByRole("button", { name: "Sign in", exact: true }).click();
	await page.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
	const call = async (method, path, data) => {
		const response = await page.request.fetch(origin + path, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic setup failed (${response.status()}).`);
		const body = await response.text();
		return body ? JSON.parse(body) : null;
	};
	const suffix = Date.now().toString(36);
	const group = await call("POST", "/api/v1/groups", { name: `Recovery group ${suffix}` });
	const project = await call("POST", `/api/v1/groups/${group.id}/projects`, { name: `Recovery project ${suffix}` });
	const first = (await call("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
	const second = await call("POST", `/api/v1/projects/${project.id}/environments`, { name: "Recovery second" });
	const secondName = `other-environment-${suffix}`;
	await call("POST", `/api/v1/environments/${second.id}/tokens`, { name: secondName, role: "developer", ttl_seconds: 3600 });
	await page.goto(origin + `/settings/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(first.id)}`);
	await page.locator("#environment-settings > summary").click();
	const panel = page.locator("#credentials-title").locator("../..");
	await panel.getByRole("heading", { name: "Service credentials" }).waitFor();
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	await panel.getByRole("heading", { name: "بيانات اعتماد الخدمة" }).waitFor();
	const issue = panel.getByRole("button", { name: "إصدار بيانات الاعتماد", exact: true });
	const tokenName = panel.getByLabel("اسم بيانات الاعتماد", { exact: true });
	const reload = panel.getByRole("button", { name: "إعادة تحميل بيانات الاعتماد", exact: true });
	let dropIssue = true, corruptIssue = false, rejectIssue = false, failRefresh = false;
	await page.route("**/tokens", async (route) => {
		if (dropIssue && route.request().method() === "POST") { dropIssue = false; await route.fetch(); await route.abort("failed"); }
		else if (corruptIssue && route.request().method() === "POST") { corruptIssue = false; await route.fetch(); await route.fulfill({ status: 201, contentType: "application/json", body: '{"token":{}}' }); }
		else if (rejectIssue && route.request().method() === "POST") { rejectIssue = false; await route.fulfill({ status: 400, body: "synthetic rejection" }); }
		else if (failRefresh && route.request().method() === "GET") { failRefresh = false; await route.fulfill({ status: 503, body: "synthetic unavailable" }); }
		else await route.continue();
	});
	const firstLost = `lost-issue-${suffix}`;
	await tokenName.fill(firstLost);
	await issue.click();
	await panel.getByRole("alert").getByText("تعذّر تأكيد إصدار بيانات الاعتماد. لا يمكن استعادة السر الذي يُعرض مرة واحدة. راجع القائمة المحدّثة وألغِ أي بيانات اعتماد غير مرغوبة قبل إصدار أخرى.").waitFor({ timeout: 5000 });
	await panel.locator("li").filter({ hasText: firstLost }).waitFor();
	check(await panel.getByLabel("بيانات اعتماد الخدمة الجديدة").count() === 0, "A lost one-time secret appeared recoverable.");
	await page.getByRole("button", { name: "Switch to English" }).click();
	await panel.getByRole("alert").getByText("Could not confirm whether the credential was issued. Its one-time secret cannot be recovered. Review the refreshed list and revoke any unwanted credential before issuing another.").waitFor();
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	const secondLost = `lost-issue-reload-${suffix}`;
	dropIssue = true; failRefresh = true;
	await tokenName.fill(secondLost);
	await issue.click();
	await panel.getByRole("alert").getByText("تعذّر تأكيد إصدار بيانات الاعتماد. لا يمكن استعادة السر الذي يُعرض مرة واحدة. أعد تحميل القائمة وألغِ أي بيانات اعتماد غير مرغوبة قبل إصدار أخرى.").waitFor();
	check(await issue.isDisabled(), "Issuing remained enabled before recovery list refresh.");
	check(await panel.getByRole("button", { name: `إلغاء بيانات اعتماد ${firstLost}` }).isDisabled(), "Revoking remained enabled before recovery list refresh.");
	await reload.click();
	await panel.getByRole("alert").getByText("تعذّر تأكيد إصدار بيانات الاعتماد. لا يمكن استعادة السر الذي يُعرض مرة واحدة. راجع القائمة المحدّثة وألغِ أي بيانات اعتماد غير مرغوبة قبل إصدار أخرى.").waitFor();
	await panel.locator("li").filter({ hasText: secondLost }).waitFor();
	check(await issue.isEnabled(), "Issue did not recover after list refresh.");
	const issueKnown = async (name) => { await tokenName.fill(name); await issue.click(); await panel.getByLabel("بيانات اعتماد الخدمة الجديدة").waitFor(); await panel.locator("li").filter({ hasText: name }).waitFor(); };
	const savedButUnlisted = `saved-refresh-${suffix}`;
	failRefresh = true;
	await tokenName.fill(savedButUnlisted);
	await issue.click();
	await panel.getByRole("alert").getByText("تم إصدار بيانات الاعتماد، لكن تعذّر تحديث القائمة. انسخها الآن، ثم أعد تحميل القائمة.").waitFor();
	const previousSecret = await panel.getByLabel("بيانات اعتماد الخدمة الجديدة").inputValue();
	check(previousSecret.length > 20 && await issue.isDisabled(), "A known issued secret or reload lock was lost.");
	await reload.click();
	await panel.locator("li").filter({ hasText: savedButUnlisted }).waitFor();
	check(await panel.getByLabel("بيانات اعتماد الخدمة الجديدة").inputValue() === previousSecret, "Reload discarded an issued secret.");
	rejectIssue = true;
	await tokenName.fill(`rejected-follow-up-${suffix}`);
	await issue.click();
	await panel.getByRole("alert").getByText("تعذّر إصدار بيانات الاعتماد. تحقّق من الاسم ومدة الصلاحية.").waitFor();
	check(await panel.getByLabel("بيانات اعتماد الخدمة الجديدة").inputValue() === previousSecret, "A rejected follow-up discarded the prior secret.");
	const anotherLost = `lost-with-previous-${suffix}`;
	dropIssue = true;
	await tokenName.fill(anotherLost);
	await issue.click();
	await panel.getByRole("alert").getByText("تعذّر تأكيد إصدار بيانات الاعتماد. لا يمكن استعادة السر الذي يُعرض مرة واحدة. راجع القائمة المحدّثة وألغِ أي بيانات اعتماد غير مرغوبة قبل إصدار أخرى.").waitFor();
	await panel.getByText("بيانات الاعتماد أدناه صدرت سابقًا.").waitFor();
	check(await panel.getByLabel("بيانات اعتماد الخدمة الجديدة").inputValue() === previousSecret, "A lost issue response discarded the prior secret.");
	const malformed = `malformed-success-${suffix}`;
	corruptIssue = true;
	await tokenName.fill(malformed);
	await issue.click();
	await panel.getByRole("alert").getByText("تعذّر تأكيد إصدار بيانات الاعتماد. لا يمكن استعادة السر الذي يُعرض مرة واحدة. راجع القائمة المحدّثة وألغِ أي بيانات اعتماد غير مرغوبة قبل إصدار أخرى.").waitFor();
	await panel.locator("li").filter({ hasText: malformed }).waitFor();
	check(await panel.getByLabel("بيانات اعتماد الخدمة الجديدة").inputValue() === previousSecret, "A malformed success discarded the prior secret.");
	const revokeName = `lost-revoke-${suffix}`;
	await issueKnown(revokeName);
	let dropRevoke = true, unavailableRevoke = false;
	await page.route("**/tokens/*", async (route) => {
		if (dropRevoke && route.request().method() === "DELETE") { dropRevoke = false; await route.fetch(); await route.abort("failed"); }
		else if (unavailableRevoke && route.request().method() === "DELETE") { unavailableRevoke = false; await route.fulfill({ status: 503, body: "synthetic unavailable" }); }
		else await route.continue();
	});
	await panel.getByRole("button", { name: `إلغاء بيانات اعتماد ${revokeName}` }).click();
	await panel.getByText("تم إلغاء بيانات الاعتماد.", { exact: true }).waitFor();
	await panel.locator("li").filter({ hasText: revokeName }).getByText("أُلغيَت", { exact: false }).waitFor();
	check(await panel.getByLabel("بيانات اعتماد الخدمة الجديدة").count() === 0, "Confirmed revoked secret remained visible.");
	const revokeReload = `lost-revoke-reload-${suffix}`;
	await issueKnown(revokeReload);
	dropRevoke = true; failRefresh = true;
	await panel.getByRole("button", { name: `إلغاء بيانات اعتماد ${revokeReload}` }).click();
	await panel.getByRole("alert").getByText("تعذّر تأكيد إلغاء بيانات الاعتماد. أعد تحميل القائمة قبل المحاولة مجددًا.").waitFor();
	check(await issue.isDisabled(), "Issuing remained enabled while revoke outcome was unknown.");
	check(await panel.getByLabel("بيانات اعتماد الخدمة الجديدة").count() === 1, "The one-time secret was discarded before revocation was confirmed.");
	await reload.click();
	await panel.getByText("تم إلغاء بيانات الاعتماد.", { exact: true }).waitFor();
	check(await panel.getByLabel("بيانات اعتماد الخدمة الجديدة").count() === 0, "Confirmed revoked secret remained visible after reload.");
	const unconfirmedRevoke = `unconfirmed-revoke-${suffix}`;
	await issueKnown(unconfirmedRevoke);
	unavailableRevoke = true;
	await panel.getByRole("button", { name: `إلغاء بيانات اعتماد ${unconfirmedRevoke}` }).click();
	await panel.getByRole("alert").getByText("تعذّر تأكيد إلغاء بيانات الاعتماد. راجع القائمة المحدّثة قبل المحاولة مجددًا.").waitFor();
	check(await panel.getByLabel("بيانات اعتماد الخدمة الجديدة").count() === 1, "An unconfirmed revoke discarded the secret.");
	check(await panel.getByRole("button", { name: `إلغاء بيانات اعتماد ${unconfirmedRevoke}` }).isEnabled(), "An active credential could not be retried.");
	await panel.getByRole("button", { name: `إلغاء بيانات اعتماد ${unconfirmedRevoke}` }).click();
	await panel.getByText("تم إلغاء بيانات الاعتماد.", { exact: true }).waitFor();
	await page.unroute("**/tokens/*");
	const raceName = `revoke-race-${suffix}`;
	await issueKnown(raceName);
	let reached, release;
	const requestReached = new Promise((resolve) => { reached = resolve; });
	const responseGate = new Promise((resolve) => { release = resolve; });
	await page.route("**/tokens/*", async (route) => {
		if (route.request().method() === "DELETE") { const response = await route.fetch(); reached(); await responseGate; await route.fulfill({ response }); }
		else await route.continue();
	});
	await panel.getByRole("button", { name: `إلغاء بيانات اعتماد ${raceName}` }).click();
	await requestReached;
	await page.getByLabel("البيئة", { exact: true }).selectOption(second.id);
	await panel.locator("li").filter({ hasText: secondName }).waitFor();
	release();
	await page.waitForFunction(() => !document.querySelector("#token-name").closest("form").querySelector("button").disabled);
	check(await panel.locator("li").filter({ hasText: secondName }).count() === 1, "The old environment response overwrote the new list.");
	check(await panel.getByText("تم إلغاء بيانات الاعتماد.", { exact: true }).count() === 0, "The old environment response changed the new environment's status.");
	check(await panel.getByRole("alert").count() === 0, "The old environment response raised an error in the new environment.");
	await page.unroute("**/tokens/*");
	await page.getByLabel("البيئة", { exact: true }).selectOption(first.id);
	const raceFailure = `revoke-race-failure-${suffix}`;
	await issueKnown(raceFailure);
	const failedRequestReached = new Promise((resolve) => { reached = resolve; });
	const failedResponseGate = new Promise((resolve) => { release = resolve; });
	await page.route("**/tokens/*", async (route) => {
		if (route.request().method() === "DELETE") { await route.fetch(); reached(); await failedResponseGate; await route.abort("failed"); }
		else await route.continue();
	});
	await panel.getByRole("button", { name: `إلغاء بيانات اعتماد ${raceFailure}` }).click();
	await failedRequestReached;
	await page.getByLabel("البيئة", { exact: true }).selectOption(second.id);
	await panel.locator("li").filter({ hasText: secondName }).waitFor();
	release();
	await page.waitForFunction(() => !document.querySelector("#token-name").closest("form").querySelector("button").disabled);
	check(await panel.locator("li").filter({ hasText: secondName }).count() === 1, "The old environment failure overwrote the new list.");
	check(await panel.getByRole("alert").count() === 0, "The old environment failure raised an error in the new environment.");
	await page.unroute("**/tokens/*");
	await page.unroute("**/tokens");
	return { result: "PASS", checks: ["lost issue and list recovery", "unrecoverable and previously issued secrets", "malformed successful response", "lost revoke confirmed and unknown", "reload failure and retry", "pending revoke environment switch"] };
}
