/* Run only against disposable local-account instances on 8057 or 8058. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(["http://127.0.0.1:8057", "http://127.0.0.1:8058"].includes(origin), "Use only the disposable authentication fixture.");
	const root = origin.endsWith(":8058") ? "/sandbox/" : "/";
	const errors = [];
	const assets = [];
	page.on("pageerror", (error) => errors.push(error.message));
	page.on("response", (response) => {
		if (response.url().includes("devlab-arabic-") && response.url().endsWith(".woff2")) assets.push(response.status());
	});
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.emulateMedia({ colorScheme: "light" });
	const destination = root + "projects?source=synthetic";
	await page.goto(origin + root + "auth/login?return_to=" + encodeURIComponent(destination));
	const switchEnglish = page.getByRole("button", { name: "Switch to English" });
	if (await switchEnglish.isVisible()) await switchEnglish.click();
	await page.getByLabel("Appearance", { exact: true }).selectOption("light");
	const switchArabic = page.getByRole("button", { name: "التبديل إلى العربية" });
	await switchArabic.focus();
	await page.keyboard.press("Enter");
	await page.getByRole("heading", { name: "تسجيل الدخول", exact: true }).waitFor();
	check(await page.locator("html").getAttribute("lang") === "ar" && await page.locator("html").getAttribute("dir") === "rtl", "The sign-in page did not switch to Arabic and RTL.");
	check(await page.locator("html").getAttribute("data-bs-theme") === "light", "Light appearance was not applied.");
	await page.screenshot({ path: `../auth-arabic-evidence/login-${root === "/" ? "root" : "nested"}-rtl-light.png` });
	await page.getByLabel("المظهر", { exact: true }).selectOption("dark");
	check(await page.locator("html").getAttribute("data-bs-theme") === "dark", "The appearance control did not work in Arabic.");
	await page.getByLabel("اسم المستخدم", { exact: true }).fill("admin");
	await page.getByLabel("كلمة المرور", { exact: true }).fill("synthetic-invalid-password");
	const failed = page.waitForResponse((response) => response.url().endsWith(root + "auth/login") && response.request().method() === "POST");
	await page.getByRole("button", { name: "تسجيل الدخول", exact: true }).click();
	check((await failed).status() === 401, "Invalid credentials were not rejected.");
	const error = page.getByRole("alert");
	await error.getByText("اسم المستخدم أو كلمة المرور غير صحيحة.").waitFor();
	const untranslated = await page.locator("[data-auth-text]").evaluateAll((nodes) => nodes.filter((node) => node.textContent === node.getAttribute("data-auth-text")).map((node) => node.getAttribute("data-auth-text")));
	check(untranslated.length === 0, "An authentication label was not translated.");
	check(await page.locator("input[name='return_to']").inputValue() === destination, "Failed sign-in lost the safe return destination.");
	check(!(await page.content()).includes("synthetic-invalid-password"), "The failed password appeared in the document.");
	await page.setViewportSize({ width: 320, height: 900 });
	await page.evaluate(() => document.fonts.ready);
	const layout = await page.evaluate(() => {
		const controls = [...document.querySelectorAll("header button, header select")].map((node) => node.getBoundingClientRect());
		return { width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, controls: controls.map((rect) => ({ left: rect.left, right: rect.right })) };
	});
	check(layout.scroll <= layout.width && layout.controls.every((rect) => rect.left >= 0 && rect.right <= layout.width), "Arabic sign-in overflows on a narrow screen.");
	check(assets.length > 0 && assets.every((status) => status === 200), "The Arabic font was not served successfully.");
	const contrast = await error.evaluate((node) => {
		const foreground = getComputedStyle(node).color;
		let ancestor = node, background = "transparent";
		while (ancestor) {
			const color = getComputedStyle(ancestor).backgroundColor;
			if (color !== "rgba(0, 0, 0, 0)" && color !== "transparent") { background = color; break; }
			ancestor = ancestor.parentElement;
		}
		const luminance = (value) => {
			const channels = value.match(/[\d.]+/g).slice(0, 3).map(Number).map((channel) => {
				const c = channel / 255;
				return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
			});
			return 0.2126 * channels[0] + 0.7152 * channels[1] + 0.0722 * channels[2];
		};
		const a = luminance(foreground), b = luminance(background);
		return (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05);
	});
	check(contrast >= 4.5, "The Arabic error text has insufficient contrast.");
	await page.screenshot({ path: `../auth-arabic-evidence/login-${root === "/" ? "root" : "nested"}-rtl-dark.png`, fullPage: true });
	await page.getByLabel("اسم المستخدم", { exact: true }).fill("admin");
	await page.getByLabel("كلمة المرور", { exact: true }).fill("synthetic-arabic-admin-password");
	await page.getByRole("button", { name: "تسجيل الدخول", exact: true }).click();
	await page.waitForURL((url) => url.pathname === root + "projects" && url.searchParams.get("source") === "synthetic");
	await page.getByRole("button", { name: "Switch to English" }).waitFor();
	check(await page.locator("html").getAttribute("lang") === "ar" && await page.locator("html").getAttribute("data-bs-theme") === "dark", "Language or appearance did not persist into the workspace.");
	const other = await page.context().newPage();
	await other.goto(origin + root + "auth/signed-out");
	await other.getByRole("heading", { name: "تم تسجيل الخروج", exact: true }).waitFor();
	await other.getByRole("button", { name: "Switch to English" }).click();
	await page.getByRole("button", { name: "التبديل إلى العربية" }).waitFor();
	await other.getByRole("button", { name: "التبديل إلى العربية" }).click();
	await page.getByRole("button", { name: "Switch to English" }).waitFor();
	await other.close();
	await page.getByRole("button", { name: "تسجيل الخروج", exact: true }).click();
	await page.waitForURL(origin + root + "auth/signed-out");
	await page.getByRole("heading", { name: "تم تسجيل الخروج", exact: true }).waitFor();
	await page.getByRole("link", { name: "تسجيل الدخول", exact: true }).click();
	await page.getByRole("heading", { name: "تسجيل الدخول", exact: true }).waitFor();
	await page.getByRole("button", { name: "Switch to English" }).click();
	await page.getByRole("heading", { name: "Sign in", exact: true }).waitFor();
	check(await page.locator("html").getAttribute("dir") === "ltr", "English did not restore LTR.");
	const noScript = await page.context().browser().newContext({ javaScriptEnabled: false });
	try {
		const fallback = await noScript.newPage();
		await fallback.goto(origin + root + "auth/login");
		check(await fallback.getByRole("button", { name: "التبديل إلى العربية" }).count() === 0, "A nonfunctional language control appeared without JavaScript.");
		await fallback.getByLabel("Username").fill("admin");
		await fallback.getByLabel("Password").fill("synthetic-arabic-admin-password");
		await fallback.getByRole("button", { name: "Sign in", exact: true }).click();
		await fallback.waitForURL(origin + root + "workspace");
	} finally {
		await noScript.close();
	}
	const noStorage = await page.context().browser().newContext();
	try {
		await noStorage.addInitScript(() => Object.defineProperty(window, "localStorage", { get() { throw new Error("storage unavailable"); } }));
		const fallback = await noStorage.newPage();
		await fallback.goto(origin + root + "auth/login");
		await fallback.getByRole("button", { name: "التبديل إلى العربية" }).click();
		await fallback.getByRole("heading", { name: "تسجيل الدخول", exact: true }).waitFor();
		await fallback.reload();
		await fallback.getByRole("heading", { name: "Sign in", exact: true }).waitFor();
	} finally {
		await noStorage.close();
	}
	check(errors.length === 0, "The authentication language flow raised a browser exception.");
	return { result: "PASS", root, checks: ["keyboard language switch", "localized failure and safe return path", "Arabic font, error contrast and mobile dark layout", "workspace and cross-tab persistence", "signed-out page", "no-JavaScript sign-in", "storage-unavailable fallback"] };
}
