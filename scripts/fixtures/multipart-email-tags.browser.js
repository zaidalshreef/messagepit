/* Run only against disposable workspaces on 8077/8177, 8078/8178 or 8079/8179. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(["http://127.0.0.1:8077", "http://127.0.0.1:8078", "http://127.0.0.1:8079"].includes(origin), "Use only a disposable workspace.");
	const standalone = origin.endsWith(":8079");
	const local = origin.endsWith(":8078");
	const errors = [];
	page.on("pageerror", (error) => errors.push(error.message));
	if (local) {
		await page.goto(origin + "/auth/login");
		await page.getByLabel("Username").fill("admin");
		await page.getByLabel("Password").fill("synthetic-mailgun-admin-password");
		await page.getByRole("button", { name: "Sign in", exact: true }).click();
		await page.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
	}
	const api = async (method, path, data) => {
		const response = await page.request.fetch(origin + path, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic setup failed (${response.status()}).`);
		return response.json();
	};
	let group, project, environment;
	const headers = {};
	if (!standalone) {
		group = await api("POST", "/api/v1/groups", { name: "Synthetic tag group" });
		project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "Synthetic tag project" });
		environment = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
		if (local) {
			const token = await api("POST", `/api/v1/environments/${environment.id}/tokens`, { name: "browser capture", role: "developer", ttl_seconds: 3600 });
			headers.Authorization = "Basic " + Buffer.from(`api:${token.secret}`).toString("base64");
		} else headers["X-DevLab-Environment"] = environment.id;
	}
	const port = standalone ? 8179 : local ? 8178 : 8177;
	const send = async (path, fields) => {
		const boundary = "DevLabSyntheticMultipartBoundary";
		const body = fields.map(([name, value]) => `--${boundary}\r\nContent-Disposition: form-data; name="${name}"\r\n\r\n${value}\r\n`).join("") + `--${boundary}--\r\n`;
		const response = await page.request.post(`http://127.0.0.1:${port}/v3/example.test/${path}`, {
			headers: { ...headers, "Content-Type": `multipart/form-data; boundary=${boundary}` }, data: body,
		});
		check(response.status() === 200 && (await response.json()).id, "Tagged synthetic email was not captured.");
	};
	await send("messages", [["from", "sender@example.test"], ["to", "recipient@example.test"], ["subject", "Synthetic multipart tags"], ["text", "Synthetic body"], ["o:tag", "browser-QA"], ["o:tag", "browser-qa"], ["o:tag", "مرحبا <literal>"]]);
	const mime = "From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Synthetic MIME tags\r\n\r\nSynthetic body\r\n";
	await send("messages.mime", [["to", "recipient@example.test"], ["message", mime], ["o:tag", "browser-mime"], ["o:tag", "مرحبا <literal>"]]);
	await page.setViewportSize({ width: 1440, height: 900 });
	if (standalone) {
		const query = new URLSearchParams({ q: 'tag-exact:"browser-mime"' });
		await page.goto(origin + "/search?" + query);
		await page.getByText("Synthetic MIME tags", { exact: true }).first().waitFor();
		check(await page.getByText("Synthetic multipart tags", { exact: true }).count() === 0, "Standalone exact tag filter included another message.");
		const link = page.locator("#message-page a.badge").filter({ hasText: "browser-mime" }).first();
		check(new URL(await link.getAttribute("href"), origin).searchParams.get("q") === 'tag-exact:"browser-mime"', "Standalone tag badge did not use the exact filter.");
	} else {
		await page.goto(origin + `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(environment.id)}`);
		await page.getByRole("button", { name: /Synthetic multipart tags/ }).click();
		const detail = page.locator("#project-capture-detail");
		await detail.getByRole("button", { name: "Show emails with tag browser-QA", exact: true }).waitFor();
		await detail.getByRole("button", { name: "Show emails with tag browser-qa", exact: true }).waitFor();
		await detail.getByRole("button", { name: "Show emails with tag مرحبا <literal>" }).waitFor();
		check(await detail.locator("literal").count() === 0, "Application tag was interpreted as markup.");
		await Promise.all([
			page.waitForResponse((response) => response.url().includes("/messages-by-tag?") && response.status() === 200),
			detail.getByRole("button", { name: "Show emails with tag browser-QA", exact: true }).click(),
		]);
		await page.getByRole("button", { name: /Synthetic MIME tags/ }).waitFor({ state: "detached" });
		check(await page.getByRole("button", { name: /Synthetic multipart tags/ }).count() === 1, "Multipart tag filter lost its message.");
		await page.getByRole("button", { name: "Clear filter" }).click();
		await page.getByRole("button", { name: /Synthetic MIME tags/ }).click();
		await detail.getByRole("button", { name: "Show emails with tag browser-mime" }).waitFor();
		await page.setViewportSize({ width: 320, height: 900 });
		await page.emulateMedia({ colorScheme: "dark", reducedMotion: "reduce" });
		await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
		await detail.getByRole("button", { name: "عرض الرسائل ذات الوسم browser-mime" }).waitFor();
		const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
		check(layout.scroll <= layout.width && layout.dir === "rtl" && layout.theme === "dark", "Tagged email overflows on Arabic dark mobile.");
		await detail.locator(".devlab-email-tags").scrollIntoViewIfNeeded();
		await page.screenshot({ path: `../mailgun-application-tags-evidence/${local ? "local" : "open"}-mobile.png` });
	}
	check(errors.length === 0, "Tagged email navigation raised a browser error.");
	return { result: "PASS", mode: standalone ? "standalone" : local ? "local-account" : "open", checks: ["both input formats", "literal tags", "exact filtering", "isolated workspace"] };
}
