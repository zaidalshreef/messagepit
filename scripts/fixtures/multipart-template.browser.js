/* Run only in disposable workspaces on 8790/8190 (open) or 8791/8191 (local). */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(["http://127.0.0.1:8790", "http://127.0.0.1:8791"].includes(origin), "Use only a disposable workspace.");
	const open = origin.endsWith(":8790");
	const errors = [];
	page.on("pageerror", (error) => errors.push(error.message));
	if (!open) {
		await page.goto(origin + "/auth/login");
		await page.getByLabel("Username").fill("admin");
		await page.getByLabel("Password").fill("synthetic-multipart-admin-password");
		await page.getByRole("button", { name: "Sign in", exact: true }).click();
		await page.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
	}
	const api = async (method, path, data, expected = 200) => {
		const response = await page.request.fetch(origin + path, { method, data, headers: { Origin: origin } });
		check(response.status() === expected, `Synthetic setup returned ${response.status()} for ${method}.`);
		const text = await response.text();
		return text ? JSON.parse(text) : null;
	};
	const group = await api("POST", "/api/v1/groups", { name: `Template browser ${Date.now()}` }, 201);
	const project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "Template capture" }, 201);
	const environment = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
	await api("POST", `/api/v1/environments/${environment.id}/email-templates`, {
		name: "Synthetic welcome", reference: "welcome-v1", subject: "Welcome {{name}}", html: "<p>Hello {{name}} from {{city}}</p>",
	}, 201);
	const headers = {};
	if (open) headers["X-DevLab-Environment"] = environment.id;
	else {
		const token = await api("POST", `/api/v1/environments/${environment.id}/tokens`, { name: "synthetic browser", role: "developer", ttl_seconds: 3600 }, 201);
		headers.Authorization = "Basic " + Buffer.from(`api:${token.secret}`).toString("base64");
	}
	const response = await page.request.post(`http://127.0.0.1:${open ? 8190 : 8191}/v3/example.test/messages`, {
		headers,
		multipart: {
			from: "sender@example.test", to: "reader@example.test", bcc: "blind@example.test", template: "welcome-v1",
			"t:variables": JSON.stringify({ name: "<Ali & Co>", city: "Riyadh", private: "synthetic-hidden-value" }),
			"t:text": "yes", "v:scenario": "synthetic-browser-metadata", "o:tag": "browser-template",
			attachment: { name: "report.bin", mimeType: "application/octet-stream", buffer: Buffer.from([0, 1, 254, 255]) },
		},
	});
	check(response.status() === 200 && (await response.json()).id, "The template message was not captured.");
	const batchResponse = await page.request.post(`http://127.0.0.1:${open ? 8190 : 8191}/v3/example.test/messages`, {
		headers,
		multipart: {
			from: "sender@example.test", to: "alice@example.test, bob@example.test", bcc: "blind@example.test",
			subject: "Batch %recipient.name%", text: "Hello %recipient.name%",
			"v:identifier": "%recipient.id%",
			"recipient-variables": JSON.stringify({ "alice@example.test": { name: "Alice", id: 1, private: "private-alice" }, "bob@example.test": { name: "Bob", id: 2, private: "private-bob" } }),
		},
	});
	check(batchResponse.status() === 200 && (await batchResponse.json()).id, "The personalized batch was not captured.");
	const mime = [
		"From: sender@example.test", "To: %recipient%", "Bcc: blind@example.test", "Subject: MIME %recipient.name%",
		'X-Mailgun-Recipient-Variables: {"alice@example.test":{"name":"Alice","unused":"private-mime-alice"},"bob@example.test":{"name":"Bob","unused":"private-mime-bob"}}',
		'X-Mailgun-Variables: {"campaign":"mime-browser-%recipient.name%"}',
		"MIME-Version: 1.0", "Content-Type: text/plain; charset=utf-8", "Content-Transfer-Encoding: base64", "",
		Buffer.from("MIME hello %recipient.name%").toString("base64"), "",
	].join("\r\n");
	const mimeResponse = await page.request.post(`http://127.0.0.1:${open ? 8190 : 8191}/v3/example.test/messages.mime`, {
		headers,
		multipart: { to: "alice@example.test, bob@example.test", "v:source": "form-%recipient.name%", message: { name: "message.eml", mimeType: "message/rfc822", buffer: Buffer.from(mime) } },
	});
	check(mimeResponse.status() === 200 && (await mimeResponse.json()).id, "The personalized MIME batch was not captured.");
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.emulateMedia({ colorScheme: "light", reducedMotion: "reduce" });
	await page.goto(origin + `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(environment.id)}`);
	const english = page.getByRole("button", { name: "Switch to English" });
	if (await english.isVisible()) await english.click();
	await page.getByRole("link", { name: "Inbox", exact: true }).click();
	await page.getByRole("button", { name: /Welcome <Ali & Co>/ }).click();
	const detail = page.locator("#project-capture-detail");
	await detail.getByRole("heading", { name: "Application metadata", exact: true }).waitFor();
	await detail.getByText("synthetic-browser-metadata", { exact: true }).waitFor();
	await detail.getByText("<blind@example.test>", { exact: true }).waitFor();
	check(await detail.getByText("synthetic-hidden-value", { exact: true }).count() === 0, "Template-only data appeared in the details.");
	const frame = page.frameLocator('iframe[title="Email preview"]');
	await frame.locator("body").getByText("Hello <Ali & Co> from Riyadh").waitFor();
	check(await frame.locator("img").count() === 0, "Template data was interpreted as markup.");
	await detail.getByRole("button", { name: "Plain text", exact: true }).click();
	await detail.getByText("Hello <Ali & Co> from Riyadh", { exact: true }).waitFor();
	const attachment = detail.getByRole("link", { name: "report.bin", exact: true });
	await attachment.waitFor();
	const download = await page.request.get(new URL(await attachment.getAttribute("href"), origin).href);
	check(download.status() === 200 && (await download.body()).equals(Buffer.from([0, 1, 254, 255])), "Attachment bytes changed.");
	for (const [name, email, other] of [["Alice", "alice@example.test", "bob@example.test"], ["Bob", "bob@example.test", "alice@example.test"]]) {
		await page.getByRole("button", { name: new RegExp(`Batch ${name}`) }).click();
		await detail.getByRole("heading", { name: `Batch ${name}`, exact: true }).waitFor();
		await detail.getByText(`<${email}>`, { exact: true }).waitFor();
		await detail.getByText(`Hello ${name}`, { exact: true }).waitFor();
		check(await detail.getByText(`<${other}>`, { exact: true }).count() === 0, "Another To recipient appeared in the selected capture.");
		check(await detail.getByText("private-alice", { exact: true }).count() === 0 && await detail.getByText("private-bob", { exact: true }).count() === 0, "Unused recipient data appeared in the details.");
	}
	for (const [name, email, other] of [["Alice", "alice@example.test", "bob@example.test"], ["Bob", "bob@example.test", "alice@example.test"]]) {
		await page.getByRole("button", { name: new RegExp(`MIME ${name}`) }).click();
		await detail.getByRole("heading", { name: `MIME ${name}`, exact: true }).waitFor();
		await detail.getByText(`<${email}>`, { exact: true }).waitFor();
		await detail.getByText(`MIME hello ${name}`, { exact: true }).waitFor();
		await detail.getByText(`mime-browser-${name}`, { exact: true }).waitFor();
		await detail.getByText(`form-${name}`, { exact: true }).waitFor();
		check(await detail.getByText(`<${other}>`, { exact: true }).count() === 0, "Another MIME To recipient appeared in the selected capture.");
		const rawLink = detail.getByRole("link", { name: "Download raw email", exact: true });
		const downloaded = await page.request.get(new URL(await rawLink.getAttribute("href"), origin).href);
		const raw = await downloaded.text();
		check(downloaded.status() === 200 && !raw.toLowerCase().includes("x-mailgun-recipient-variables") && !raw.includes("private-mime-alice") && !raw.includes("private-mime-bob"), "MIME recipient data was exposed in the raw message.");
	}
	await page.getByRole("button", { name: /Batch Bob/ }).click();
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark", reducedMotion: "reduce" });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	await detail.getByRole("heading", { name: "بيانات التطبيق الوصفية", exact: true }).waitFor();
	const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir }));
	check(layout.scroll <= layout.width && layout.dir === "rtl", "Details overflow in Arabic mobile view.");
	check(errors.length === 0, "The template capture flow raised a browser exception.");
	return { result: "PASS", mode: open ? "open" : "local-account", checks: ["rendered inbox", "individualized recipients", "personalized MIME", "text and HTML", "private variables", "metadata", "blind recipient", "attachment", "Arabic mobile"] };
}
