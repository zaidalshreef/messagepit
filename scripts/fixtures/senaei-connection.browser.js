/* Run only against disposable workspaces on 8063 (open) or 8064 (local accounts). */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(["http://127.0.0.1:8063", "http://127.0.0.1:8064"].includes(origin), "Use only a disposable guide workspace.");
	const open = origin.endsWith(":8063");
	const errors = [];
	page.on("pageerror", (error) => errors.push(error.message));
	await page.addInitScript(() => {
		window.syntheticCopied = [];
		Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText: async (value) => window.syntheticCopied.push(value) } });
	});
	if (!open) {
		await page.goto(origin + "/auth/login");
		const english = page.getByRole("button", { name: "Switch to English" });
		if (await english.isVisible()) await english.click();
		await page.getByLabel("Username").fill("admin");
		await page.getByLabel("Password").fill("synthetic-guide-admin-password");
		await page.getByRole("button", { name: "Sign in", exact: true }).click();
		await page.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
	}
	const api = async (method, target, data) => {
		const response = await page.request.fetch(origin + target, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic setup failed (${response.status()}).`);
		const text = await response.text();
		return text ? JSON.parse(text) : null;
	};
	const group = await api("POST", "/api/v1/groups", { name: `Senaei guide ${Date.now()}` });
	const project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "Synthetic project" });
	const environment = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.emulateMedia({ colorScheme: "light" });
	await page.goto(origin + `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(environment.id)}`);
	const english = page.getByRole("button", { name: "Switch to English" });
	if (await english.isVisible()) await english.click();
	await page.getByRole("button", { name: "API mocks", exact: true }).click();
	await page.getByRole("link", { name: "Connection details", exact: true }).click();
	const guide = page.locator("#integration .devlab-connection-guide");
	await guide.getByLabel("Environment ID", { exact: true }).waitFor();
	check(await guide.getByRole("heading", { name: "SMS (Senaei)", exact: true }).count() === 1, "Senaei SMS connection guidance is missing.");
	const senaeiGuide = guide.locator("details").filter({ has: page.getByText("Senaei SMS setup", { exact: true }) });
	await senaeiGuide.getByText("Senaei SMS setup", { exact: true }).click();
	check(await senaeiGuide.getByText("SMS_DRIVER=oursms", { exact: true }).isVisible(), "The runtime driver example is missing.");
	check(await senaeiGuide.getByText("SMS_BASE_URL=<listener-url>/msgs/sms", { exact: true }).isVisible(), "The runtime endpoint example is missing.");
	if (open) {
		check(await senaeiGuide.getByText("SMS_TOKEN=<optional test value>", { exact: true }).isVisible(), "Open-mode token guidance is missing.");
		check(await senaeiGuide.getByText("MP_OPEN_CAPTURE_ENVIRONMENT", { exact: true }).isVisible(), "Open-mode default environment guidance is missing.");
		check(await senaeiGuide.getByText(/This default also applies to SMTP and HTTP captures/).isVisible(), "The shared default's effect on other captures is missing.");
	} else {
		check(await senaeiGuide.getByText("SMS_TOKEN=<developer credential>", { exact: true }).isVisible(), "Credential guidance is missing.");
		check(await guide.getByRole("button", { name: "Manage service credentials" }).isVisible(), "Administrator credential management is missing.");
	}
	await guide.getByRole("button", { name: "Copy environment ID", exact: true }).click();
	await guide.getByRole("status").getByText("Environment ID copied.").waitFor();
	check((await page.evaluate(() => window.syntheticCopied.at(-1))) === environment.id, "The guide copied the wrong environment.");
	if (!open) {
		const username = `guide-viewer-${Date.now()}`;
		await api("POST", "/api/v1/local-users", { username, password: "synthetic-viewer-password" });
		await api("POST", `/api/v1/groups/${group.id}/members`, { subject: username });
		await api("POST", `/api/v1/projects/${project.id}/members`, { subject: username, role: "viewer" });
		const viewer = await page.context().browser().newContext();
		try {
			const target = await viewer.newPage();
			await target.goto(origin + "/auth/login");
			await target.getByLabel("Username").fill(username);
			await target.getByLabel("Password").fill("synthetic-viewer-password");
			await target.getByRole("button", { name: "Sign in", exact: true }).click();
			await target.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
			await target.goto(origin + `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(environment.id)}`);
			await target.getByRole("link", { name: "View connection guide" }).click();
			const viewerGuide = target.locator("#integration .devlab-connection-guide");
			await viewerGuide.getByText("Ask a project administrator to issue a service credential.").waitFor();
			check(await viewerGuide.getByRole("button", { name: "Manage service credentials" }).count() === 0, "Viewer was offered credential management.");
			const viewerSenaeiGuide = viewerGuide.locator("details").filter({ has: target.getByText("Senaei SMS setup", { exact: true }) });
			await viewerSenaeiGuide.getByText("Senaei SMS setup", { exact: true }).click();
			check(await viewerSenaeiGuide.getByText("SMS_TOKEN=<developer credential>", { exact: true }).isVisible(), "Viewer cannot see the credential guidance.");
		} finally {
			await viewer.close();
		}
	}
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark" });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	await guide.getByRole("heading", { name: "الرسائل النصية (صناعي)", exact: true }).waitFor();
	await guide.getByRole("status").getByText("تم نسخ معرّف البيئة.").waitFor();
	check(await guide.getByLabel("معرّف البيئة", { exact: true }).inputValue() === environment.id, "Language switching changed the environment.");
	check(await guide.evaluate((node) => getComputedStyle(node).direction) === "rtl", "Arabic guide is not right to left.");
	const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
	check(layout.scroll <= layout.width && layout.dir === "rtl" && layout.theme === "dark", "Arabic guide overflows at mobile width.");
	await guide.getByRole("heading", { name: "الرسائل النصية (صناعي)" }).evaluate((node) => node.scrollIntoView({ block: "start" }));
	await page.screenshot({ path: `../senaei-open-sms-evidence/guide-${open ? "open" : "auth"}-rtl-dark.png` });
	check(errors.length === 0, "The guide raised a browser exception.");
	return { result: "PASS", mode: open ? "open" : "local-account", checks: ["Senaei runtime instructions", "mode-specific credentials", "environment copy", ...(open ? [] : ["viewer guidance"]), "Arabic RTL mobile"] };
}
