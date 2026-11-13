/* Run only against disposable workspaces on 8077/8177 (open) or 8078/8178 (local). */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(["http://127.0.0.1:8077", "http://127.0.0.1:8078"].includes(origin), "Use only a disposable Mailgun workspace.");
	const open = origin.endsWith(":8077");
	const errors = [];
	page.on("pageerror", (error) => errors.push(error.message));
	if (!open) {
		await page.goto(origin + "/auth/login");
		const english = page.getByRole("button", { name: "Switch to English" });
		if (await english.isVisible()) await english.click();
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
	const group = await api("POST", "/api/v1/groups", { name: `Mailgun browser ${Date.now()}` });
	const project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "Synthetic Mailgun" });
	const environment = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
	const headers = {};
	const postmarkHeaders = {};
	if (open) {
		headers["X-DevLab-Environment"] = environment.id;
		postmarkHeaders["X-DevLab-Environment"] = environment.id;
	}
	else {
		const token = await api("POST", `/api/v1/environments/${environment.id}/tokens`, { name: "synthetic browser", role: "developer", ttl_seconds: 3600 });
		headers.Authorization = "Basic " + Buffer.from(`api:${token.secret}`).toString("base64");
		postmarkHeaders["X-Postmark-Server-Token"] = token.secret;
	}
	const response = await page.request.post(`http://127.0.0.1:${open ? 8177 : 8178}/v3/example.test/messages`, {
		headers,
		multipart: {
			from: "sender@example.test", to: "first@example.test, second@example.test", bcc: "blind@example.test",
			subject: "Synthetic Mailgun browser", text: "Synthetic captured body",
			"v:scenario": "mailgun-browser-meta-qa", "v:unsafe": "<img src=x onerror=alert(1)>",
			"h:X-Browser-Header": "<img src=x onerror=alert(2)>",
			attachment: { name: "report.bin", mimeType: "application/octet-stream", buffer: Buffer.from([0, 1, 2, 254, 255]) },
		},
	});
	check(response.status() === 200 && (await response.json()).id, "The synthetic Mailgun message was not captured.");
	const mimeMessage = ["From: sender@example.test", "To: visible@example.test", "Bcc: blind-mime@example.test", "Subject: Synthetic Mailgun MIME", "X-Browser-Trace: mime-original", "Content-Type: text/plain; charset=utf-8", "", "Synthetic MIME browser body", ""].join("\r\n");
	const mimeResponse = await page.request.post(`http://127.0.0.1:${open ? 8177 : 8178}/v3/example.test/messages.mime`, {
		headers,
		multipart: {
			to: "visible@example.test, blind-mime@example.test",
			message: { name: "message.eml", mimeType: "message/rfc822", buffer: Buffer.from(mimeMessage) },
			"h:X-Browser-Trace": "mime-form",
		},
	});
	check(mimeResponse.status() === 200 && (await mimeResponse.json()).id, "The synthetic Mailgun MIME message was not captured.");
	const postmarkMessage = { From: "sender@example.test", To: "visible@example.test", Bcc: "blind-postmark@example.test", Subject: "Synthetic Postmark browser", TextBody: "Synthetic Postmark browser body", Metadata: { scenario: "browser-meta-qa", unsafe: "<img src=x onerror=alert(1)>" } };
	const postmarkResponse = await page.request.post(`http://127.0.0.1:${open ? 8177 : 8178}/email`, { headers: postmarkHeaders, data: postmarkMessage });
	check(postmarkResponse.status() === 200 && (await postmarkResponse.json()).ErrorCode === 0, "The synthetic Postmark message was not captured.");
	const batchResponse = await page.request.post(`http://127.0.0.1:${open ? 8177 : 8178}/email/batch`, { headers: postmarkHeaders, data: [{ ...postmarkMessage, Subject: "Synthetic Postmark batch" }, { ...postmarkMessage, To: "invalid" }] });
	const batchResults = await batchResponse.json();
	check(batchResponse.status() === 200 && batchResults.length === 2 && batchResults[0].ErrorCode === 0 && batchResults[1].ErrorCode !== 0, "Postmark batch results did not report the invalid item.");
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.emulateMedia({ colorScheme: "light", reducedMotion: "reduce" });
	await page.goto(origin + `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(environment.id)}`);
	const english = page.getByRole("button", { name: "Switch to English" });
	if (await english.isVisible()) await english.click();
	await page.getByRole("button", { name: "API mocks", exact: true }).click();
	await page.getByRole("link", { name: "Connection details", exact: true }).click();
	const guide = page.locator("#integration .devlab-connection-guide");
	await guide.getByRole("heading", { name: "Email", exact: true }).waitFor();
	const emailGuide = guide.getByRole("region", { name: "Email", exact: true });
	const httpGuide = emailGuide.locator("details").filter({ has: page.getByText("HTTP API", { exact: true }) });
	await httpGuide.locator("summary").click();
	check(await httpGuide.getByText("/v3/mail/send", { exact: true }).isVisible(), "Generic email endpoint guidance is missing.");
	check(await guide.getByText("Email and SMS are captured for testing; they are not delivered.").isVisible(), "Capture-only guidance is missing.");
	if (open) check(await guide.getByText("X-DevLab-Environment: <environment-id>", { exact: true }).isVisible(), "Environment guidance is missing.");
	else check(await guide.getByText("Authorization: Bearer <developer-credential>", { exact: true }).isVisible(), "Credential guidance is missing.");
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark", reducedMotion: "reduce" });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	await guide.getByRole("heading", { name: "البريد الإلكتروني", exact: true }).waitFor();
	const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
	check(layout.scroll <= layout.width && layout.dir === "rtl" && layout.theme === "dark", "Connection guide overflows in Arabic dark mode.");
	await guide.getByRole("heading", { name: "البريد الإلكتروني", exact: true }).scrollIntoViewIfNeeded();
	await page.screenshot({ path: `../mailgun-custom-header-evidence/${open ? "open" : "local"}-compat-guide-mobile.png` });
	await page.getByRole("button", { name: "Switch to English" }).click();
	await page.getByRole("link", { name: "Inbox", exact: true }).click();
	await page.getByRole("button", { name: /Synthetic Mailgun browser/ }).click();
	const detail = page.locator("#project-capture-detail");
	await detail.getByRole("heading", { name: "Application metadata", exact: true }).waitFor();
	await detail.getByText("mailgun-browser-meta-qa", { exact: true }).waitFor();
	await detail.getByText("<img src=x onerror=alert(1)>", { exact: true }).waitFor();
	check(await detail.locator("img[src=x]").count() === 0, "Mailgun variable was interpreted as markup.");
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	await detail.getByRole("heading", { name: "بيانات التطبيق الوصفية", exact: true }).waitFor();
	const variableLayout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir }));
	check(variableLayout.scroll <= variableLayout.width && variableLayout.dir === "rtl", "Mailgun variables overflow on Arabic mobile.");
	await detail.getByRole("heading", { name: "بيانات التطبيق الوصفية", exact: true }).scrollIntoViewIfNeeded();
	await page.screenshot({ path: `../mailgun-custom-header-evidence/${open ? "open" : "local"}-mailgun-metadata-mobile.png` });
	await page.getByRole("button", { name: "Switch to English" }).click();
	await detail.getByRole("link", { name: "report.bin", exact: true }).waitFor();
	await detail.getByText("<blind@example.test>", { exact: true }).waitFor();
	await detail.getByRole("button", { name: "Headers", exact: true }).click();
	const emailHeaders = detail.getByRole("region", { name: "Email headers" });
	await emailHeaders.getByText("<img src=x onerror=alert(2)>", { exact: true }).waitFor();
	check(await emailHeaders.locator("img").count() === 0, "Mailgun custom header was interpreted as markup.");
	await emailHeaders.getByRole("searchbox", { name: "Filter headers" }).fill("X-Browser-Header");
	check(await emailHeaders.getByText("<img src=x onerror=alert(2)>", { exact: true }).isVisible(), "Mailgun header filtering failed.");
	await detail.getByRole("button", { name: "Headers", exact: true }).click();
	const download = await page.request.get(new URL(await detail.getByRole("link", { name: "report.bin", exact: true }).getAttribute("href"), origin).href);
	check(download.status() === 200 && (await download.body()).equals(Buffer.from([0, 1, 2, 254, 255])), "Mailgun attachment bytes changed.");
	await detail.getByRole("button", { name: "Back to captures", exact: true }).click();
	await page.getByRole("button", { name: /Synthetic Mailgun MIME/ }).click();
	await detail.getByText("<blind-mime@example.test>", { exact: true }).waitFor();
	await detail.getByText("Synthetic MIME browser body", { exact: true }).waitFor();
	await detail.getByRole("button", { name: "Headers", exact: true }).click();
	await emailHeaders.getByText("mime-form", { exact: true }).waitFor();
	await emailHeaders.getByText("mime-original", { exact: true }).waitFor();
	await emailHeaders.getByRole("searchbox", { name: "Filter headers" }).fill("X-Browser-Trace");
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	const arabicHeaders = detail.getByRole("region", { name: "ترويسات البريد الإلكتروني" });
	check(await arabicHeaders.getByText("mime-form", { exact: true }).isVisible() && await arabicHeaders.getByText("mime-original", { exact: true }).isVisible(), "Repeated MIME headers are missing in Arabic.");
	const headerLayout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir }));
	check(headerLayout.scroll <= headerLayout.width && headerLayout.dir === "rtl", "Mailgun headers overflow in Arabic mobile view.");
	await arabicHeaders.getByText("mime-form", { exact: true }).scrollIntoViewIfNeeded();
	await page.screenshot({ path: `../mailgun-custom-header-evidence/${open ? "open" : "local"}-headers-mobile.png` });
	await page.getByRole("button", { name: "Switch to English" }).click();
	await detail.getByRole("button", { name: "Headers", exact: true }).click();
	await detail.getByRole("button", { name: "Back to captures", exact: true }).click();
	await page.locator("#project-capture-list button").filter({ has: page.getByText("Synthetic Postmark browser", { exact: true }) }).click();
	await detail.getByText("<blind-postmark@example.test>", { exact: true }).waitFor();
	await detail.getByText("Synthetic Postmark browser body", { exact: true }).waitFor();
	await detail.getByRole("heading", { name: "Application metadata", exact: true }).waitFor();
	await detail.getByText("browser-meta-qa", { exact: true }).waitFor();
	await detail.getByText("<img src=x onerror=alert(1)>", { exact: true }).waitFor();
	check(await detail.locator("img[src=x]").count() === 0, "Metadata was interpreted as markup.");
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.emulateMedia({ colorScheme: "light", reducedMotion: "reduce" });
	await page.screenshot({ path: `../mailgun-custom-header-evidence/${open ? "open" : "local"}-details-desktop.png` });
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark", reducedMotion: "reduce" });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	await detail.getByRole("heading", { name: "بيانات التطبيق الوصفية", exact: true }).waitFor();
	const metadataLayout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir }));
	check(metadataLayout.scroll <= metadataLayout.width && metadataLayout.dir === "rtl", "Metadata details overflow on Arabic mobile.");
	await detail.getByRole("heading", { name: "بيانات التطبيق الوصفية", exact: true }).evaluate((node) => node.scrollIntoView({ block: "center" }));
	await page.screenshot({ path: `../mailgun-custom-header-evidence/${open ? "open" : "local"}-details-mobile.png` });
	check(errors.length === 0, "The Mailgun flow raised a browser exception.");
	return { result: "PASS", mode: open ? "open" : "local-account", checks: ["connection guide", "Mailgun variables and headers", "repeated MIME headers", "Mailgun and Postmark captures", "Postmark mixed batch", "Bcc and attachment", "safe text", "Arabic dark mobile"] };
}
