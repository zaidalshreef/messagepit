/* Run only against disposable open 8077, local-account 8078 or standalone 8079 workspaces. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(["http://127.0.0.1:8077", "http://127.0.0.1:8078", "http://127.0.0.1:8079"].includes(origin), "Use only a disposable SMTP workspace.");
	const local = origin.endsWith(":8078");
	const standalone = origin.endsWith(":8079");
	const errors = [];
	page.on("pageerror", (error) => errors.push(error.message));
	if (local) {
		await page.goto(origin + "/auth/login");
		await page.getByLabel("Username").fill("admin");
		await page.getByLabel("Password").fill("synthetic-smtp-metadata-admin-password");
		await page.getByRole("button", { name: "Sign in", exact: true }).click();
		await page.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
	}
	const get = async (path) => {
		const response = await page.request.get(origin + path);
		check(response.ok(), "Synthetic fixture lookup failed.");
		return response.json();
	};
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.emulateMedia({ colorScheme: "light", reducedMotion: "reduce" });
	if (standalone) {
		await page.goto(origin + "/mailbox");
		await page.getByRole("link", { name: /Synthetic SMTP metadata/ }).click();
	} else {
		let group = "__messagepit_legacy_group__", project = "__messagepit_legacy_project__", environment = "__messagepit_legacy_environment__";
		if (local) {
			group = (await get("/api/v1/groups")).groups.find((item) => item.name === "SMTP metadata fixture").id;
			project = (await get(`/api/v1/groups/${group}/projects`)).projects.find((item) => item.name === "SMTP metadata project").id;
			environment = (await get(`/api/v1/projects/${project}/environments`)).environments[0].id;
		}
		await page.goto(origin + `/projects?group=${encodeURIComponent(group)}&project=${encodeURIComponent(project)}&environment=${encodeURIComponent(environment)}`);
		await page.getByRole("button", { name: /Synthetic SMTP metadata/ }).click();
	}
	let metadata = page.locator(".devlab-capture-metadata");
	await metadata.getByText("smtp-browser-metadata", { exact: true }).waitFor();
	await metadata.getByText("مرحبا", { exact: true }).waitFor();
	await metadata.getByText("<img src=x onerror=alert(1)>", { exact: true }).waitFor();
	await metadata.getByText("trace2", { exact: true }).waitFor();
	check(await metadata.locator("img").count() === 0, "Metadata was interpreted as markup.");
	await metadata.scrollIntoViewIfNeeded();
	await page.screenshot({ path: `../smtp-application-metadata-evidence/${standalone ? "standalone" : local ? "local" : "open"}-desktop.png` });
	if (standalone) {
		await page.goto(origin + "/mailbox");
		await page.getByRole("link", { name: /Synthetic SMTP unavailable/ }).click();
	} else {
		await page.getByRole("button", { name: /Synthetic SMTP unavailable/ }).click();
	}
	metadata = page.locator(".devlab-capture-metadata");
	await metadata.getByText("Some application metadata cannot be shown here. Check the headers in the original email.").waitFor();
	check(await metadata.locator("dl").count() === 0, "The warning displayed incomplete metadata as complete.");
	if (!standalone) {
		await page.setViewportSize({ width: 320, height: 900 });
		await page.emulateMedia({ colorScheme: "dark", reducedMotion: "reduce" });
		await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
		await metadata.getByText("تعذّر عرض بعض بيانات التطبيق الوصفية هنا. راجع الترويسات في الرسالة الأصلية.").waitFor();
		const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
		check(layout.scroll <= layout.width && layout.dir === "rtl" && layout.theme === "dark", "The Arabic warning overflows or uses the wrong theme.");
		await metadata.scrollIntoViewIfNeeded();
		await page.screenshot({ path: `../smtp-application-metadata-evidence/${local ? "local" : "open"}-mobile.png` });
	}
	check(errors.length === 0, "The SMTP metadata view raised a browser exception.");
	return { result: "PASS", mode: standalone ? "standalone" : local ? "local-account" : "open", checks: ["SMTP capture", "shared metadata view", "safe rendering", "unavailable warning", "Arabic mobile"] };
}
