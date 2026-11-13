// Run only with the disposable application on an isolated container network.
const assert = require("node:assert/strict");
const path = require("node:path");

const sdkPrefix = process.env.SENDGRID_SDK_DIR;
if (!sdkPrefix || !path.isAbsolute(sdkPrefix)) throw new Error("Set SENDGRID_SDK_DIR to the isolated SDK prefix.");
const mode = process.argv[2];
if (!["local", "open"].includes(mode)) throw new Error("Select local or open mode.");
const origin = "http://127.0.0.1:8025";
const captureOrigin = "http://127.0.0.1:8100";
const mail = require(path.join(sdkPrefix, "node_modules", "@sendgrid", "mail"));
const { Client } = require(path.join(sdkPrefix, "node_modules", "@sendgrid", "client"));
const version = require(path.join(sdkPrefix, "node_modules", "@sendgrid", "mail", "package.json")).version;

async function main() {
	for (let attempt = 0; ; attempt++) {
		try {
			if ((await fetch(origin + "/readyz")).ok) break;
		} catch {
			/* The isolated application is starting. */
		}
		if (attempt >= 90) throw new Error("Disposable workspace did not become ready.");
		await new Promise((resolve) => setTimeout(resolve, 500));
	}
	let cookie = "";
	if (mode === "local") {
		const login = await fetch(origin + "/auth/login", {
			method: "POST",
			redirect: "manual",
			headers: { Origin: origin, "Content-Type": "application/x-www-form-urlencoded" },
			body: new URLSearchParams({
				username: "admin",
				password: "synthetic-email-admin-password",
				return_to: "/workspace",
			}),
		});
		assert.equal(login.status, 303, "Synthetic login failed.");
		cookie = login.headers.get("set-cookie")?.split(";", 1)[0] || "";
		assert.ok(cookie.startsWith("messagepit_session="), "Synthetic session was not issued.");
	}
	async function api(method, target, payload, expected = 200) {
		const headers = { Origin: origin };
		if (cookie) headers.Cookie = cookie;
		if (payload !== undefined) headers["Content-Type"] = "application/json";
		const response = await fetch(origin + target, {
			method,
			headers,
			body: payload === undefined ? undefined : JSON.stringify(payload),
		});
		assert.equal(response.status, expected, `Synthetic API returned ${response.status}.`);
		const text = await response.text();
		return text ? JSON.parse(text) : null;
	}
	const group = await api("POST", "/api/v1/groups", { name: "Synthetic SDK categories" }, 201);
	const environments = [];
	for (const name of ["Allowed", "Other"]) {
		const project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name }, 201);
		environments.push((await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0].id);
	}
	const [env, other] = environments;
	let writer, viewer;
	if (mode === "local") {
		writer = await api(
			"POST",
			`/api/v1/environments/${env}/tokens`,
			{ name: "SDK writer", role: "developer", ttl_seconds: 3600 },
			201,
		);
		viewer = await api(
			"POST",
			`/api/v1/environments/${env}/tokens`,
			{ name: "SDK viewer", role: "viewer", ttl_seconds: 3600 },
			201,
		);
	}
	function sdk(secret) {
		const client = new Client();
		client.setApiKey(secret || "SG.synthetic-test-key");
		client.setDefaultRequest("baseUrl", captureOrigin + "/");
		client.setDefaultHeader("X-DevLab-Environment", mode === "open" ? env : other);
		const request = client.request.bind(client);
		client.request = (options, ...args) => {
			const target = new URL(options.url, client.defaultRequest.baseUrl);
			assert.equal(target.origin, captureOrigin, "SDK attempted a non-local host.");
			assert.equal(target.pathname, "/v3/mail/send", "SDK attempted an unexpected endpoint.");
			assert.equal(options.method, "POST", "SDK attempted an unexpected method.");
			return request(options, ...args);
		};
		mail.setClient(client);
		return mail;
	}
	const categories = ["sdk-alpha", "sdk-beta", "SDK-Alpha"];
	const message = {
		from: "sender@example.test",
		to: ["one@example.test", "two@example.test"],
		subject: "Synthetic SDK categories",
		text: "Synthetic body",
		categories,
	};
	const [response] = await sdk(writer?.secret).send(message);
	assert.equal(response.statusCode, 202, "SDK category send was not accepted.");
	const visible = await api("GET", `/api/v1/environments/${env}/messages`);
	assert.equal(visible.messages.length, 2, "Expected two scoped captures.");
	assert.equal(
		(await api("GET", `/api/v1/environments/${other}/messages`)).messages.length,
		0,
		"Capture escaped its environment.",
	);
	for (const item of visible.messages) {
		assert.deepEqual([...item.Tags].sort(), [...categories].sort(), "SDK categories were not saved as tags.");
		const raw = await fetch(origin + `/api/v1/environments/${env}/messages/${item.ID}/raw`, {
			headers: cookie ? { Cookie: cookie } : {},
		});
		assert.equal(raw.status, 200, "Raw capture was unavailable.");
		assert.match(await raw.text(), /X-SMTPAPI:.*"category"/i, "Compatibility header was lost.");
	}
	const exact = await api(
		"GET",
		`/api/v1/environments/${env}/messages-by-tag?tag=${encodeURIComponent(categories[0])}`,
	);
	assert.equal(exact.messages.length, 2, "Exact tag filter lost an SDK capture.");
	assert.equal(
		(await api("GET", `/api/v1/environments/${other}/messages-by-tag?tag=${encodeURIComponent(categories[0])}`))
			.messages.length,
		0,
		"Tag filter crossed environments.",
	);
	const personalized = {
		from: "sender@example.test",
		subject: "Hello {{name}}",
		text: "Text for {{name}}",
		html: "<p>مرحبا {{name}}</p>",
		replyTo: { email: "reply@example.test", name: "Support {{name}}" },
		personalizations: [
			{ to: "alice@example.test", substitutions: { name: "Alice" } },
			{ to: "badr@example.test", substitutions: { name: "بدر" } },
		],
	};
	assert.equal((await sdk(writer?.secret).send(personalized))[0].statusCode, 202, "Personalized SDK send failed.");
	const personalizedMessages = (await api("GET", `/api/v1/environments/${env}/messages`)).messages;
	for (const [email, name] of [
		["alice@example.test", "Alice"],
		["badr@example.test", "بدر"],
	]) {
		const item = personalizedMessages.find((capture) => capture.To?.[0]?.Address === email);
		assert.ok(item, "Personalized capture is missing.");
		const detail = await api("GET", `/api/v1/environments/${env}/messages/${item.ID}`);
		assert.equal(detail.Subject, `Hello ${name}`);
		assert.match(detail.Text, new RegExp(`Text for ${name}`));
		assert.match(detail.HTML, new RegExp(`مرحبا ${name}`));
		assert.equal(detail.ReplyTo[0].Name, `Support ${name}`);
	}
	let invalidPersonalization;
	try {
		await sdk(writer?.secret).send({
			...personalized,
			personalizations: [
				personalized.personalizations[0],
				{ to: "invalid@example.test", substitutions: { name: "bad\r\nBcc: hidden@example.test" } },
			],
		});
	} catch (error) {
		invalidPersonalization = error.code;
	}
	assert.equal(invalidPersonalization, 400, "Invalid personalized subject was not rejected.");
	assert.equal(
		(await api("GET", `/api/v1/environments/${env}/messages`)).messages.length,
		4,
		"Invalid request partially captured.",
	);
	assert.equal(
		(await api("GET", `/api/v1/environments/${other}/messages`)).messages.length,
		0,
		"Personalized capture escaped its environment.",
	);
	const template = (
		await api(
			"POST",
			`/api/v1/environments/${env}/email-templates`,
			{
				name: "Synthetic welcome",
				subject: "Welcome {{name}}",
				text: "Hello {{name}}",
				html: "<p>{{name}}</p>",
			},
			201,
		)
	).template;
	const templated = {
		from: "sender@example.test",
		templateId: template.id,
		personalizations: [
			{ to: "template-one@example.test", dynamicTemplateData: { name: "Alice" } },
			{ to: "template-two@example.test", dynamicTemplateData: { name: "<بدر>" } },
		],
	};
	assert.equal((await sdk(writer?.secret).send(templated))[0].statusCode, 202, "SDK template send failed.");
	const templateMessages = (await api("GET", `/api/v1/environments/${env}/messages`)).messages;
	for (const [email, name, escaped] of [
		["template-one@example.test", "Alice", "Alice"],
		["template-two@example.test", "<بدر>", "&lt;بدر&gt;"],
	]) {
		const item = templateMessages.find((capture) => capture.To?.[0]?.Address === email);
		assert.ok(item, "Template capture is missing.");
		const detail = await api("GET", `/api/v1/environments/${env}/messages/${item.ID}`);
		assert.equal(detail.Subject, `Welcome ${name}`);
		assert.match(detail.Text, new RegExp(`Hello ${name}`));
		assert.equal(detail.HTML.trim(), `<p>${escaped}</p>`);
	}
	let missingTemplate;
	try {
		await sdk(writer?.secret).send({ ...templated, templateId: "d-00000000000000000000000000000000" });
	} catch (error) {
		missingTemplate = error.code;
	}
	assert.equal(missingTemplate, 400, "Missing template was not rejected.");
	assert.equal(
		(await api("GET", `/api/v1/environments/${env}/messages`)).messages.length,
		6,
		"Missing template changed captures.",
	);
	assert.equal(
		(await api("GET", `/api/v1/environments/${other}/messages`)).messages.length,
		0,
		"Template capture escaped its environment.",
	);
	const duplicate = {
		...message,
		to: "three@example.test",
		subject: "Synthetic unavailable categories",
		categories: ["duplicate", "duplicate"],
	};
	assert.equal(
		(await sdk(writer?.secret).send(duplicate))[0].statusCode,
		202,
		"Previously accepted categories were rejected.",
	);
	const items = (await api("GET", `/api/v1/environments/${env}/messages`)).messages;
	const invalid = items.find((item) => item.Subject === duplicate.subject);
	const detail = await api("GET", `/api/v1/environments/${env}/messages/${invalid.ID}`);
	assert.equal(detail.CaptureTagsUnavailable, true, "Unavailable tag status was not exposed.");
	assert.deepEqual(detail.Tags, [], "Unavailable categories were partially indexed.");
	if (mode === "local") {
		let denied;
		try {
			await sdk(viewer.secret).send(message);
		} catch (error) {
			denied = error.code;
		}
		assert.equal(denied, 401, "Viewer credential sent a capture.");
		await api("DELETE", `/api/v1/environments/${env}/tokens/${writer.token.id}`, undefined, 204);
		denied = undefined;
		try {
			await sdk(writer.secret).send(message);
		} catch (error) {
			denied = error.code;
		}
		assert.equal(denied, 401, "Revoked credential sent a capture.");
		assert.equal(
			(await api("GET", `/api/v1/environments/${env}/messages`)).messages.length,
			7,
			"Denied sends changed captures.",
		);
	}
	console.log(
		JSON.stringify({
			result: "PASS",
			mode,
			sdkVersion: version,
			checks: [
				"real SDK",
				"tags and raw header",
				"personalized subject, text, HTML and reply name",
				"local template capture with per-recipient data",
				"invalid personalization rollback",
				"exact filter",
				"scope",
				"unavailable fallback",
				"credential denial",
			],
		}),
	);
}

main().catch((error) => {
	console.error("SDK category verification failed:", error.message);
	process.exitCode = 1;
});
