/* Run only against the disposable local-account fixture on port 8063. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = "http://127.0.0.1:8063";
	check(new URL(page.url()).origin === origin, "Use only the disposable account workspace.");
	const errors = [];
	page.on("pageerror", (error) => errors.push(error.message));
	await page.context().clearCookies();
	await page.evaluate(() => localStorage.clear());
	await page.addInitScript(() => {
		window.confirm = (message) => { window.__accountConfirmMessage = message; return true; };
	});
	const login = async (target, username, password) => {
		await target.goto(origin + "/auth/login");
		await target.getByLabel("Username", { exact: true }).fill(username);
		await target.getByLabel("Password", { exact: true }).fill(password);
		await target.getByRole("button", { name: "Sign in", exact: true }).click();
		await target.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
	};
	await page.setViewportSize({ width: 1440, height: 900 });
	await login(page, "admin", "synthetic-account-admin-password");
	await page.goto(origin + "/settings/accounts");
	await page.getByRole("heading", { name: "Local accounts" }).waitFor();
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	await page.getByRole("heading", { name: "الحسابات المحلية" }).waitFor();
	check(await page.locator("html").getAttribute("dir") === "rtl", "Account settings did not use RTL.");
	check(await page.getByText("متاح باللغة الإنجليزية", { exact: true }).count() === 0, "The obsolete English-only notice remains.");
	const account = page.locator("#local-accounts");
	const suffix = Date.now().toString(36).slice(-4);
	const username = "account-" + suffix + "x".repeat(52);
	const secondUser = "second-" + suffix;
	let failRefresh = false;
	await page.route("**/api/v1/local-users", async (route) => {
		if (failRefresh && route.request().method() === "GET") {
			failRefresh = false;
			await route.fulfill({ status: 503, body: "synthetic unavailable" });
		} else await route.continue();
	});
	await account.getByLabel("اسم المستخدم", { exact: true }).fill(username);
	await account.getByLabel("كلمة المرور المؤقتة", { exact: true }).fill("synthetic-account-user-password");
	failRefresh = true;
	await account.getByRole("button", { name: "إنشاء مستخدم", exact: true }).click();
	await account.getByRole("alert").getByText("تم إنشاء المستخدم، لكن تعذر تحديث القائمة. أعد تحميل الصفحة لعرضه.").waitFor();
	check(await account.getByLabel("كلمة المرور المؤقتة", { exact: true }).inputValue() === "", "The temporary password remained after creation.");
	await page.unroute("**/api/v1/local-users");
	await page.reload();
	await account.getByText(username, { exact: true }).waitFor();
	await account.getByLabel("اسم المستخدم", { exact: true }).fill(username);
	await account.getByLabel("كلمة المرور المؤقتة", { exact: true }).fill("synthetic-account-user-password");
	await account.getByRole("button", { name: "إنشاء مستخدم", exact: true }).click();
	await account.getByRole("alert").getByText("اسم المستخدم موجود مسبقًا").waitFor();
	const uncertainUser = "uncertain-" + suffix;
	let loseResponse = true;
	await page.route("**/api/v1/local-users", async (route) => {
		if (loseResponse && route.request().method() === "POST") {
			loseResponse = false;
			await route.fetch();
			await route.abort("failed");
		} else await route.continue();
	});
	await account.getByLabel("اسم المستخدم", { exact: true }).fill(uncertainUser);
	await account.getByLabel("كلمة المرور المؤقتة", { exact: true }).fill("synthetic-uncertain-password");
	await account.getByRole("button", { name: "إنشاء مستخدم", exact: true }).click();
	await account.getByRole("alert").getByText("تعذر تأكيد التغيير. حدّث الصفحة قبل المحاولة مرة أخرى.").waitFor();
	check(await account.getByLabel("كلمة المرور المؤقتة", { exact: true }).inputValue() === "", "The password remained after an uncertain response.");
	await page.unroute("**/api/v1/local-users");
	await page.reload();
	await account.getByText(uncertainUser, { exact: true }).waitFor();
	const created = await page.request.post(origin + "/api/v1/local-users", {
		headers: { Origin: origin }, data: { username: secondUser, password: "synthetic-second-user-password" },
	});
	check(created.status() === 201, "Could not create the second synthetic user.");
	await page.reload();
	await account.getByRole("button", { name: `إعادة تعيين كلمة المرور للمستخدم ${username}` }).click();
	await account.locator("#reset-password").fill("synthetic-unused-password");
	await account.getByRole("button", { name: `إعادة تعيين كلمة المرور للمستخدم ${secondUser}` }).click();
	check(await account.locator("#reset-password").inputValue() === "", "Changing the selected user retained a password.");
	await page.route("**/api/v1/local-users", async (route) => {
		if (failRefresh && route.request().method() === "GET") {
			failRefresh = false;
			await route.fulfill({ status: 503, body: "synthetic unavailable" });
		} else await route.continue();
	});
	failRefresh = true;
	await account.getByRole("button", { name: `تعطيل المستخدم ${secondUser}` }).click();
	await account.getByRole("alert").getByText("تم تعطيل المستخدم، لكن تعذر تحديث القائمة. أعد تحميل الصفحة لعرض التغيير.").waitFor();
	await page.unroute("**/api/v1/local-users");
	await page.reload();
	await account.locator("li").filter({ hasText: secondUser }).getByText("معطّل", { exact: true }).waitFor();
	const thirdUser = "third-" + suffix;
	const third = await page.request.post(origin + "/api/v1/local-users", {
		headers: { Origin: origin }, data: { username: thirdUser, password: "synthetic-third-user-password" },
	});
	check(third.status() === 201, "Could not create the third synthetic user.");
	await page.reload();
	await account.getByRole("button", { name: `تعطيل المستخدم ${thirdUser}` }).click();
	await account.getByRole("status").getByText("تم تعطيل المستخدم وإزالة صلاحياته.").waitFor();
	const confirmation = await page.evaluate(() => window.__accountConfirmMessage);
	check(confirmation.includes("هل تريد تعطيل المستخدم") && confirmation.includes(thirdUser), "The disable confirmation was not localized.");
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark" });
	await page.waitForFunction(() => document.documentElement.getAttribute("data-bs-theme") === "dark");
	const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
	check(layout.scroll <= layout.width && layout.dir === "rtl" && layout.theme === "dark", "Arabic account settings overflowed in dark mode.");
	await page.getByRole("button", { name: "Switch to English" }).click();
	await account.getByRole("heading", { name: "Local accounts" }).waitFor();
	check(await account.getByRole("status").getByText("User disabled and access removed.").isVisible(), "Status did not update when language changed.");
	const viewerContext = await page.context().browser().newContext();
	try {
		const viewer = await viewerContext.newPage();
		await login(viewer, username, "synthetic-account-user-password");
		await viewer.goto(origin + "/settings/accounts");
		await viewer.getByRole("button", { name: "التبديل إلى العربية" }).click();
		const ownAccount = viewer.locator("#local-accounts");
		await ownAccount.getByText("تغيير كلمة المرور الخاصة بي", { exact: true }).click();
		check(await ownAccount.getByRole("button", { name: "إنشاء مستخدم" }).count() === 0, "A non-administrator saw account administration.");
		await ownAccount.getByLabel("كلمة المرور الحالية").fill("synthetic-incorrect-password");
		await ownAccount.getByLabel("كلمة المرور الجديدة").fill("synthetic-account-new-password");
		await ownAccount.getByRole("button", { name: "تغيير", exact: true }).click();
		await ownAccount.getByRole("alert").getByText("بيانات الاعتماد غير صحيحة").waitFor();
		await ownAccount.getByLabel("كلمة المرور الحالية").fill("synthetic-account-user-password");
		await ownAccount.getByLabel("كلمة المرور الجديدة").fill("synthetic-account-new-password");
		await ownAccount.getByRole("button", { name: "تغيير", exact: true }).click();
		await viewer.waitForURL((url) => url.pathname === "/auth/login");
	} finally { await viewerContext.close(); }
	check(errors.length === 0, `Unexpected browser errors: ${errors.join(", ")}`);
	return { result: "PASS", checks: ["Arabic and English account controls", "create and duplicate", "lost response and refresh failures", "reset selection cleanup", "disable confirmation", "mobile RTL dark layout", "non-admin password change"] };
}
