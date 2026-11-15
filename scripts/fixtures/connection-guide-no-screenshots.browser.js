// The runner substitutes the mode; all data in this fixture is synthetic.
// eslint-disable-next-line no-unused-expressions -- the runner evaluates this function.
async (page) => {
	const check = (value, message) => {
		if (!value) throw new Error(message);
	};
	const mode = "__M62_MODE__";
	const expectedOrigin = "__M62_ORIGIN__";
	const origin = new URL(page.url()).origin;
	check(
		["open", "local"].includes(mode) && origin === expectedOrigin && origin.startsWith("http://127.0.0.1:"),
		"Use the isolated browser fixture runner.",
	);
	const open = mode === "open";
	const errors = [];
	page.on("pageerror", (error) => errors.push(error.message));
	const login = async (target, username, password) => {
		await target.goto(origin + "/auth/login");
		const english = target.getByRole("button", { name: "Switch to English" });
		if (await english.isVisible()) await english.click();
		await target.getByLabel("Username").fill(username);
		await target.getByLabel("Password").fill(password);
		await target.getByRole("button", { name: "Sign in", exact: true }).click();
		await target.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
	};
	if (!open) await login(page, "admin", "synthetic-m62-admin-password");
	const api = async (method, path, data) => {
		const response = await page.request.fetch(origin + path, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic setup failed (${response.status()}).`);
		const body = await response.text();
		return body ? JSON.parse(body) : null;
	};
	const group = await api("POST", "/api/v1/groups", { name: "Synthetic connection group" });
	const project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "Visible project" });
	const hidden = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "Hidden project" });
	const first = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
	const second = await api("POST", `/api/v1/projects/${project.id}/environments`, { name: "Second environment" });
	const hiddenEnvironment = (await api("GET", `/api/v1/projects/${hidden.id}/environments`)).environments[0];
	let secret = "";
	if (!open) {
		await api("POST", "/api/v1/local-users", { username: "m62-viewer", password: "synthetic-m62-viewer-password" });
		await api("POST", `/api/v1/groups/${group.id}/members`, { subject: "m62-viewer" });
		await api("POST", `/api/v1/projects/${project.id}/members`, { subject: "m62-viewer", role: "viewer" });
		secret = (
			await api("POST", `/api/v1/environments/${first.id}/tokens`, {
				name: "Synthetic developer",
				role: "developer",
				ttl_seconds: 3600,
			})
		).secret;
	}
	const route = `/settings/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(first.id)}#integration`;
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.emulateMedia({ colorScheme: "light", reducedMotion: "reduce" });
	await page.goto(origin + route);
	const english = page.getByRole("button", { name: "Switch to English" });
	if (await english.isVisible()) await english.click();
	const guide = page.locator("#integration .devlab-connection-guide");
	await guide.getByRole("heading", { name: "Email", exact: true }).waitFor();
	check(
		(await guide.getByLabel("Environment ID", { exact: true }).inputValue()) === first.id,
		"Wrong selected environment.",
	);
	const forbidden = /mailgun|postmark|senaei|senaie|laravel|compass|oursms|twilio|sendgrid|symfony/i;
	const guideText = await guide.innerText();
	check(!forbidden.test(guideText), "Guide exposed a reference or consumer product name.");
	check(!secret || !guideText.includes(secret), "Guide exposed the issued credential.");
	const sms = guide.getByRole("region", { name: "SMS", exact: true });
	if (open) {
		check(
			await sms
				.getByText("No credentials are required for this endpoint. Use the environment header shown above.")
				.isVisible(),
			"Missing open-workspace guidance.",
		);
		check(
			await guide.getByText("X-DevLab-Environment: <environment-id>", { exact: true }).isVisible(),
			"Missing open-workspace header.",
		);
		check(
			(await guide.getByRole("button", { name: "Manage service credentials" }).count()) === 0,
			"Open workspace showed credential management.",
		);
	} else {
		check(
			await sms
				.getByText(
					"Use HTTP Basic authentication. The username must match the account ID in the path; use an environment-scoped developer credential as the password.",
				)
				.isVisible(),
			"Missing Basic authentication guidance.",
		);
		check(
			await guide.getByText("Authorization: Bearer <developer-credential>", { exact: true }).isVisible(),
			"Missing Bearer guidance.",
		);
		check(
			await guide.getByRole("button", { name: "Manage service credentials" }).isVisible(),
			"Administrator credential management is missing.",
		);
	}
	await page.getByLabel("Environment", { exact: true }).selectOption(second.id);
	await page.waitForFunction(
		(id) => document.querySelector('#integration input[aria-label="Environment ID"]')?.value === id,
		second.id,
	);
	await page.reload();
	await guide.getByLabel("Environment ID", { exact: true }).waitFor();
	check(
		(await guide.getByLabel("Environment ID", { exact: true }).inputValue()) === second.id,
		"Reload lost the selected environment.",
	);
	if (!open) {
		const viewer = await page.context().browser().newContext();
		try {
			const target = await viewer.newPage();
			await login(target, "m62-viewer", "synthetic-m62-viewer-password");
			await target.goto(origin + route);
			const viewerGuide = target.locator("#integration .devlab-connection-guide");
			await viewerGuide.getByText("Ask a project administrator to issue a service credential.").waitFor();
			check(
				(await viewerGuide.getByRole("button", { name: "Manage service credentials" }).count()) === 0,
				"Viewer was offered credential management.",
			);
			await target.goto(
				origin +
					`/settings/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(hidden.id)}&environment=${encodeURIComponent(hiddenEnvironment.id)}#integration`,
			);
			await target
				.getByRole("alert")
				.getByText("This project is unavailable or you no longer have access.")
				.waitFor();
			check((await target.locator("#integration").count()) === 0, "Viewer saw an ungranted connection guide.");
			const denied = await target.request.get(origin + `/api/v1/environments/${hiddenEnvironment.id}/messages`);
			check(denied.status() === 404, "Viewer accessed another project's environment.");
		} finally {
			await viewer.close();
		}
	}
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark", reducedMotion: "reduce" });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	await guide.getByRole("heading", { name: "الرسائل النصية", exact: true }).waitFor();
	const arabic = open
		? "لا تتطلب نقطة النهاية هذه بيانات اعتماد. استخدم ترويسة البيئة الموضحة أعلاه."
		: "استخدم مصادقة HTTP Basic. يجب أن يطابق اسم المستخدم معرّف الحساب في المسار؛ واستخدم بيانات اعتماد مطور مخصّصة للبيئة ككلمة مرور.";
	check(await guide.getByText(arabic, { exact: true }).isVisible(), "Missing Arabic status guidance.");
	const layout = await page.evaluate(() => ({
		width: document.documentElement.clientWidth,
		scroll: document.documentElement.scrollWidth,
		dir: document.documentElement.dir,
		theme: document.documentElement.getAttribute("data-bs-theme"),
	}));
	check(
		layout.scroll <= layout.width && layout.dir === "rtl" && layout.theme === "dark",
		"Arabic mobile layout overflowed or had the wrong direction/theme.",
	);
	check(errors.length === 0, "The connection guide raised a browser exception.");
	return {
		result: "PASS",
		mode: open ? "open" : "local-account",
		checks: [
			"environment selection",
			"connection instructions",
			"credential privacy",
			...(open ? [] : ["viewer and project isolation"]),
			"English desktop",
			"Arabic dark narrow",
		],
	};
};
