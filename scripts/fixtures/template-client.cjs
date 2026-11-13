// Run only against the disposable, network-isolated workspace in the verifier.
const assert = require("node:assert/strict");
const path = require("node:path");

const sdkPrefix = process.env.POSTMARK_SDK_DIR;
if (!sdkPrefix || !path.isAbsolute(sdkPrefix)) throw new Error("Set POSTMARK_SDK_DIR to the isolated SDK prefix.");
const mode = process.argv[2];
if (!["local", "open"].includes(mode)) throw new Error("Select local or open mode.");
const origin = "http://127.0.0.1:8025";
const captureOrigin = "http://127.0.0.1:8100";
const { ServerClient } = require(path.join(sdkPrefix, "node_modules", "postmark"));
const version = require(path.join(sdkPrefix, "node_modules", "postmark", "package.json")).version;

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
	const group = await api("POST", "/api/v1/groups", { name: "Synthetic template clients" }, 201);
	const environments = [];
	for (const name of ["Allowed", "Other"]) {
		const project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name }, 201);
		environments.push((await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0].id);
	}
	const [env, other] = environments;
	let writer, viewer, otherWriter;
	if (mode === "local") {
		writer = await api(
			"POST",
			`/api/v1/environments/${env}/tokens`,
			{ name: "Writer", role: "developer", ttl_seconds: 3600 },
			201,
		);
		viewer = await api(
			"POST",
			`/api/v1/environments/${env}/tokens`,
			{ name: "Viewer", role: "viewer", ttl_seconds: 3600 },
			201,
		);
		otherWriter = await api(
			"POST",
			`/api/v1/environments/${other}/tokens`,
			{ name: "Other", role: "developer", ttl_seconds: 3600 },
			201,
		);
	}
	for (const template of [
		{
			name: "Welcome",
			reference: "welcome-v1",
			subject: "Welcome {{name}}",
			text: "Text {{name}}",
			html: "<STYLE/>p{color:red}</STYLE><p>{{name}}</p>",
		},
		{ name: "Receipt", reference: "1234", subject: "Receipt {{name}}", text: "Receipt body" },
	])
		await api("POST", `/api/v1/environments/${env}/email-templates`, template, 201);
	function client(secret, environment) {
		return new ServerClient(secret || "synthetic-open-token", {
			requestHost: "127.0.0.1:8100",
			useHttps: false,
			fetch: (url, options) => {
				const target = new URL(url);
				assert.equal(target.origin, captureOrigin, "SDK attempted a non-local host.");
				assert.ok(
					["/email/withTemplate", "/email/batchWithTemplates"].includes(target.pathname),
					"SDK attempted an unexpected endpoint.",
				);
				assert.equal(options.method, "POST", "SDK attempted an unexpected method.");
				return fetch(url, { ...options, headers: { ...options.headers, "X-DevLab-Environment": environment } });
			},
		});
	}
	const from = "sender@example.test";
	const message = {
		From: from,
		To: "alice@example.test",
		TemplateAlias: "welcome-v1",
		TemplateModel: { name: "<علي>" },
		Tag: "sdk-template",
		Metadata: { scenario: "reference" },
		Attachments: [{ Name: "note.txt", Content: "dGVzdA==", ContentType: "text/plain" }],
	};
	const sent = await client(writer?.secret, mode === "open" ? env : other).sendEmailWithTemplate(message);
	assert.equal(sent.ErrorCode, 0, "SDK template send failed.");
	assert.ok(sent.MessageID, "SDK template result has no ID.");
	const batch = await client(writer?.secret, env).sendEmailBatchWithTemplates([
		{
			From: from,
			To: "two@example.test",
			TemplateAlias: "welcome-v1",
			TemplateModel: { name: "Two" },
			InlineCss: false,
		},
		{ From: from, To: "missing@example.test", TemplateAlias: "missing", TemplateModel: {} },
		{ From: from, To: "three@example.test", TemplateId: 1234, TemplateModel: { name: "Three" } },
	]);
	assert.deepEqual(
		batch.map((item) => item.ErrorCode),
		[0, 1101, 0],
		"SDK batch results differ.",
	);
	const messages = (await api("GET", `/api/v1/environments/${env}/messages`)).messages;
	assert.equal(messages.length, 3, "Unexpected capture count.");
	for (const [email, subject] of [
		["alice@example.test", "Welcome <علي>"],
		["two@example.test", "Welcome Two"],
		["three@example.test", "Receipt Three"],
	]) {
		const item = messages.find((entry) => entry.To?.some((address) => address.Address === email));
		assert.ok(item, "SDK capture is missing.");
		const detail = await api("GET", `/api/v1/environments/${env}/messages/${item.ID}`);
		assert.equal(detail.Subject, subject);
		if (email === "alice@example.test") {
			assert.match(detail.HTML.replaceAll(" ", ""), /style="color:red/);
			assert.match(detail.HTML, /&lt;علي&gt;/);
			assert.equal(detail.Attachments.length, 1);
		}
		if (email === "two@example.test") assert.match(detail.HTML, /<style\s*\/>/i);
	}
	assert.equal(
		(await api("GET", `/api/v1/environments/${other}/messages`)).messages.length,
		0,
		"Capture escaped its environment.",
	);
	async function rejected(action, expected) {
		let received;
		try {
			await action();
		} catch (error) {
			received = error.statusCode || error.status;
		}
		assert.equal(received, expected, "Invalid SDK request did not fail as expected.");
	}
	const trailing = await fetch(captureOrigin + "/email/withTemplate/", {
		method: "POST",
		headers: {
			"Content-Type": "application/json",
			"X-DevLab-Environment": env,
			"X-Postmark-Server-Token": writer?.secret || "synthetic-open-token",
		},
		body: JSON.stringify({ ...message, TemplateAlias: "missing" }),
	});
	assert.equal(trailing.status, 422, "Documented trailing-slash path was not routed.");
	assert.equal((await trailing.json()).ErrorCode, 1101, "Trailing-slash path returned an unexpected error.");
	await rejected(() => client(otherWriter?.secret, other).sendEmailWithTemplate(message), 422);
	if (mode === "local") {
		await rejected(() => client(viewer.secret, env).sendEmailWithTemplate(message), 401);
		await api("DELETE", `/api/v1/environments/${env}/tokens/${writer.token.id}`, undefined, 204);
		await rejected(() => client(writer.secret, env).sendEmailWithTemplate(message), 401);
	}
	assert.equal(
		(await api("GET", `/api/v1/environments/${env}/messages`)).messages.length,
		3,
		"Denied SDK request captured a message.",
	);
	console.log(
		JSON.stringify({
			result: "PASS",
			mode,
			sdkVersion: version,
			checks: [
				"single and mixed batch",
				"named and numeric references",
				"local CSS and opt-out",
				"scope and credentials",
				"attachments",
				"no external delivery",
			],
		}),
	);
}
main().catch((error) => {
	console.error(error.message);
	process.exitCode = 1;
});
