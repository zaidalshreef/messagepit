// Run only against the verifier's disposable network-isolated workspace.
const assert = require("node:assert/strict");
const path = require("node:path");
const sdkPrefix = process.env.MAILGUN_SDK_DIR;
if (!sdkPrefix || !path.isAbsolute(sdkPrefix)) throw new Error("Set MAILGUN_SDK_DIR to the isolated SDK prefix.");
const mode = process.argv[2];
if (!["local", "open"].includes(mode)) throw new Error("Select local or open mode.");
const origin = "http://127.0.0.1:8025";
const captureOrigin = "http://127.0.0.1:8100";
const Mailgun = require(path.join(sdkPrefix, "node_modules", "mailgun.js"));
const FormData = require(path.join(sdkPrefix, "node_modules", "form-data"));
const version = require(path.join(sdkPrefix, "node_modules", "mailgun.js", "package.json")).version;

async function main() {
	for (let attempt = 0; ; attempt++) {
		try {
			if ((await fetch(origin + "/readyz")).ok) break;
		} catch {
			/* Starting. */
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
		assert.ok(cookie.startsWith("messagepit_session="), "Synthetic session missing.");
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
	const group = await api("POST", "/api/v1/groups", { name: "Synthetic multipart templates" }, 201);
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
	await api(
		"POST",
		`/api/v1/environments/${env}/email-templates`,
		{
			name: "Welcome template مرحبا",
			reference: "welcome-v1",
			subject: "Welcome {{name}}",
			html: "<p>Hello {{name}} from {{user.city}}</p>",
		},
		201,
	);
	function client(secret, environment) {
		const apiClient = new Mailgun(FormData).client({
			username: "api",
			key: secret || "synthetic-open-token",
			url: captureOrigin,
		});
		// The SDK exposes request headers internally; open mode needs the local environment selector.
		apiClient.request.headers["X-DevLab-Environment"] = environment;
		const request = apiClient.request.request.bind(apiClient.request);
		apiClient.request.request = (method, target, ...args) => {
			const url = new URL(target, captureOrigin + "/");
			assert.equal(url.origin, captureOrigin, "SDK attempted a non-local host.");
			assert.ok(
				["/v3/example.test/messages", "/v3/example.test/messages.mime"].includes(url.pathname),
				"SDK attempted an unexpected endpoint.",
			);
			assert.equal(method.toLowerCase(), "post", "SDK attempted an unexpected method.");
			return request(method, target, ...args);
		};
		return apiClient;
	}
	const message = {
		from: "sender@example.test",
		to: ["one@example.test", "two@example.test"],
		bcc: "blind@example.test",
		template: "welcome-v1",
		"v:name": "Legacy",
		"v:scenario": "sdk-template",
		"o:tag": "sdk-tag",
		"t:variables": JSON.stringify({ name: "<علي>", user: { city: "Riyadh" }, unused: "private-template-only" }),
		"t:text": "yes",
		"h:X-Synthetic": "sdk-header",
		attachment: { filename: "note.txt", data: Buffer.from("synthetic attachment"), contentType: "text/plain" },
	};
	const result = await client(writer?.secret, mode === "open" ? env : other).messages.create("example.test", message);
	assert.ok(result.id, "SDK template send returned no ID.");
	const items = (await api("GET", `/api/v1/environments/${env}/messages`)).messages;
	assert.equal(items.length, 1, "Expected one capture for the submitted recipient group.");
	const detail = await api("GET", `/api/v1/environments/${env}/messages/${items[0].ID}`);
	assert.equal(detail.Subject, "Welcome <علي>");
	assert.match(detail.HTML, /&lt;علي&gt;/);
	assert.match(detail.Text, /Hello <علي> from Riyadh/);
	assert.equal(detail.To.length, 2);
	assert.equal(detail.Bcc.length, 1);
	assert.equal(detail.CaptureMetadata.name, "Legacy");
	assert.equal(detail.CaptureMetadata.scenario, "sdk-template");
	assert.equal(detail.Attachments.length, 1);
	assert.deepEqual(detail.Tags, ["sdk-tag"]);
	const raw = await fetch(origin + `/api/v1/environments/${env}/messages/${items[0].ID}/raw`, {
		headers: cookie ? { Cookie: cookie } : {},
	});
	assert.equal(raw.status, 200);
	const rawText = await raw.text();
	assert.ok(
		!rawText.includes("private-template-only") && !rawText.includes("blind@example.test"),
		"Private model or Bcc leaked into raw MIME.",
	);
	assert.match(rawText, /X-Mailgun-Variables:/i);
	const named = {
		from: "sender@example.test",
		to: "name@example.test",
		subject: "Literal subject",
		template: "Welcome template مرحبا",
		"t:variables": JSON.stringify({ name: "Name", user: { city: "Jeddah" } }),
		"t:text": true,
	};
	assert.ok(
		(await client(writer?.secret, env).messages.create("example.test", named)).id,
		"SDK template-name send failed.",
	);
	const afterName = (await api("GET", `/api/v1/environments/${env}/messages`)).messages;
	assert.equal(afterName.length, 2);
	const namedCapture = afterName.find((entry) => entry.Subject === "Literal subject");
	assert.ok(namedCapture, "SDK subject override missing.");
	const namedRaw = await fetch(origin + `/api/v1/environments/${env}/messages/${namedCapture.ID}/raw`, {
		headers: cookie ? { Cookie: cookie } : {},
	});
	assert.equal(namedRaw.status, 200);
	assert.match(
		await namedRaw.text(),
		/Content-Type:\s*text\/plain/i,
		"Boolean text option did not generate a plain-text part.",
	);
	const batch = {
		from: "sender@example.test",
		to: ["alice@example.test", "bob@example.test"],
		cc: "copy@example.test",
		bcc: "blind@example.test",
		subject: "Batch %recipient.name%",
		template: "welcome-v1",
		"t:variables": JSON.stringify({ name: "%recipient.name%", user: { city: "%recipient.city%" } }),
		"t:text": true,
		"v:identifier": "%recipient.id%",
		"recipient-variables": JSON.stringify({
			"alice@example.test": { name: "Alice", city: "Riyadh", id: 1, unused: "private-alice" },
			"bob@example.test": { name: "Bob", city: "Jeddah", id: 2, unused: "private-bob" },
		}),
		attachment: {
			filename: "batch.txt",
			data: Buffer.from("synthetic batch attachment"),
			contentType: "text/plain",
		},
	};
	const batchResult = await client(writer?.secret, env).messages.create("example.test", batch);
	assert.ok(batchResult.id, "SDK personalized batch failed.");
	const afterBatch = (await api("GET", `/api/v1/environments/${env}/messages`)).messages;
	assert.equal(afterBatch.length, 4, "Expected one capture per To recipient.");
	for (const [name, email, otherEmail, city, id] of [
		["Alice", "alice@example.test", "bob@example.test", "Riyadh", "1"],
		["Bob", "bob@example.test", "alice@example.test", "Jeddah", "2"],
	]) {
		const entry = afterBatch.find((item) => item.Subject === `Batch ${name}`);
		assert.ok(entry, "Personalized capture missing.");
		const detail = await api("GET", `/api/v1/environments/${env}/messages/${entry.ID}`);
		assert.equal(detail.To.length, 1);
		assert.equal(detail.To[0].Address, email);
		assert.equal(detail.Cc.length, 1);
		assert.equal(detail.Bcc.length, 1);
		assert.equal(detail.Attachments.length, 1);
		assert.equal(detail.CaptureMetadata.identifier, id);
		assert.match(detail.Text, new RegExp(`Hello ${name} from ${city}`));
		assert.match(detail.HTML, new RegExp(`Hello ${name} from ${city}`));
		const downloaded = await fetch(origin + `/api/v1/environments/${env}/messages/${entry.ID}/raw`, {
			headers: cookie ? { Cookie: cookie } : {},
		});
		assert.equal(downloaded.status, 200);
		const mime = await downloaded.text();
		assert.ok(
			!mime.includes(otherEmail) &&
				!mime.includes("blind@example.test") &&
				!mime.includes("private-alice") &&
				!mime.includes("private-bob"),
			"Personalized raw MIME leaked another recipient or unused data.",
		);
	}
	const mimeContent = [
		"From: sender@example.test",
		"To: %recipient%",
		"Bcc: blind@example.test",
		"Subject: MIME Batch %recipient.name%",
		'X-Mailgun-Recipient-Variables: {"alice@example.test":{"name":"Alice MIME"},"bob@example.test":{"name":"Bob MIME"}}',
		'X-Mailgun-Variables: {"origin":"%recipient.name%","enabled":true}',
		"MIME-Version: 1.0",
		"Content-Type: multipart/mixed; boundary=fixture",
		"",
		"--fixture",
		"Content-Type: text/plain; charset=utf-8",
		"Content-Transfer-Encoding: base64",
		"",
		Buffer.from("Hello %recipient.name% from %recipient.city%").toString("base64"),
		"--fixture",
		"Content-Type: application/octet-stream",
		"Content-Disposition: attachment; filename=fixture.bin",
		"Content-Transfer-Encoding: base64",
		"",
		Buffer.from([0, 1, 2, 254, 255]).toString("base64"),
		"--fixture--",
		"",
	].join("\r\n");
	const mimeBatch = {
		to: ["alice@example.test", "bob@example.test"],
		message: mimeContent,
		"v:city": "sdk-%recipient.city%",
		"recipient-variables": JSON.stringify({
			"alice@example.test": { name: "ignored", city: "Riyadh", unused: "private-mime-alice" },
			"bob@example.test": { name: "ignored", city: "Jeddah", unused: "private-mime-bob" },
		}),
	};
	assert.ok(
		(await client(writer?.secret, env).messages.create("example.test", mimeBatch)).id,
		"SDK MIME batch failed.",
	);
	const afterMIME = (await api("GET", `/api/v1/environments/${env}/messages`)).messages;
	assert.equal(afterMIME.length, 6, "Expected one MIME capture per recipient.");
	for (const [name, email, otherEmail, city] of [
		["Alice MIME", "alice@example.test", "bob@example.test", "Riyadh"],
		["Bob MIME", "bob@example.test", "alice@example.test", "Jeddah"],
	]) {
		const entry = afterMIME.find((item) => item.Subject === `MIME Batch ${name}`);
		assert.ok(entry, "Personalized MIME capture missing.");
		const detail = await api("GET", `/api/v1/environments/${env}/messages/${entry.ID}`);
		assert.equal(detail.To.length, 1);
		assert.equal(detail.To[0].Address, email);
		assert.equal(detail.Bcc.length, 1);
		assert.equal(detail.Attachments.length, 1);
		assert.equal(detail.CaptureMetadata.origin, name);
		assert.equal(detail.CaptureMetadata.city, `sdk-${city}`);
		assert.equal(detail.CaptureMetadata.enabled, "true");
		assert.match(detail.Text, new RegExp(`Hello ${name} from ${city}`));
		const part = await fetch(
			origin +
				`/api/v1/environments/${env}/messages/${entry.ID}/part/${encodeURIComponent(detail.Attachments[0].PartID)}`,
			{ headers: cookie ? { Cookie: cookie } : {} },
		);
		assert.equal(part.status, 200);
		assert.deepEqual(Buffer.from(await part.arrayBuffer()), Buffer.from([0, 1, 2, 254, 255]));
		const rawResponse = await fetch(origin + `/api/v1/environments/${env}/messages/${entry.ID}/raw`, {
			headers: cookie ? { Cookie: cookie } : {},
		});
		assert.equal(rawResponse.status, 200);
		const raw = await rawResponse.text();
		assert.ok(
			!raw.includes(otherEmail) &&
				!raw.includes("blind@example.test") &&
				!raw.toLowerCase().includes("x-mailgun-recipient-variables") &&
				!raw.includes("private-mime-alice") &&
				!raw.includes("private-mime-bob"),
			"Personalized MIME exposed another recipient or private variables.",
		);
	}
	async function rejected(action, expected) {
		let status;
		try {
			await action();
		} catch (error) {
			status = error.status || error.statusCode;
		}
		assert.equal(status, expected, "Invalid SDK request did not fail as expected.");
	}
	await rejected(() => client(otherWriter?.secret, other).messages.create("example.test", message), 400);
	await rejected(() => client(otherWriter?.secret, other).messages.create("example.test", batch), 400);
	await rejected(
		() => client(writer?.secret, env).messages.create("example.test", { ...batch, "recipient-variables": "null" }),
		400,
	);
	const due = new Date(Date.now() + 12000).toUTCString();
	const scheduledBatch = {
		...batch,
		subject: "Scheduled batch %recipient.name%",
		"o:tag": "scheduled-batch",
		"o:deliverytime": due,
	};
	const scheduledMIME = {
		...mimeBatch,
		message: mimeContent.replace("Subject: MIME Batch", "Subject: Scheduled MIME Batch"),
		"o:tag": "scheduled-mime",
		"o:deliverytime": due,
	};
	const canceled = {
		from: "sender@example.test",
		to: "cancel@example.test",
		subject: "Scheduled cancellation fixture",
		text: "Synthetic cancellation",
		"o:deliverytime": new Date(Date.now() + 300000).toUTCString(),
	};
	const queuedBatch = await client(writer?.secret, env).messages.create("example.test", scheduledBatch);
	const queuedMIME = await client(writer?.secret, env).messages.create("example.test", scheduledMIME);
	assert.ok(queuedBatch.id && queuedMIME.id);
	assert.ok((await client(writer?.secret, env).messages.create("example.test", canceled)).id);
	const pending = (await api("GET", `/api/v1/environments/${env}/scheduled-emails`)).scheduled;
	assert.equal(pending.length, 3, "Scheduled requests did not enter the shared queue.");
	for (const [subject, result] of [
		["Scheduled batch Alice", queuedBatch],
		["Scheduled MIME Batch Alice MIME", queuedMIME],
	]) {
		const queued = pending.find((item) => item.subject === subject);
		assert.ok(queued && queued.count === 2, "A personalized scheduled batch was not summarized correctly.");
		assert.equal(queued.message_id, result.id.replace(/^<|>$/g, ""), "The scheduled message ID changed.");
	}
	assert.equal((await api("GET", `/api/v1/environments/${other}/scheduled-emails`)).scheduled.length, 0);
	assert.equal(
		(await api("GET", `/api/v1/environments/${env}/messages`)).messages.length,
		6,
		"Future captures appeared early.",
	);
	const canceledItem = pending.find((item) => item.subject === "Scheduled cancellation fixture");
	assert.ok(canceledItem, "Cancellation fixture missing from queue.");
	await api("DELETE", `/api/v1/environments/${env}/scheduled-emails/${canceledItem.id}`, undefined, 204);
	assert.ok(
		(
			await client(writer?.secret, env).messages.create("example.test", {
				...canceled,
				subject: "Scheduled past fixture",
				"o:deliverytime": new Date(Date.now() - 60000).toUTCString(),
			})
		).id,
	);
	assert.equal(
		(await api("GET", `/api/v1/environments/${env}/messages`)).messages.length,
		7,
		"Past capture was not immediate.",
	);
	if (mode === "local") {
		await rejected(() => client(viewer.secret, env).messages.create("example.test", message), 401);
		await rejected(() => client(viewer.secret, env).messages.create("example.test", mimeBatch), 401);
		await api("DELETE", `/api/v1/environments/${env}/tokens/${writer.token.id}`, undefined, 204);
		await rejected(() => client(writer.secret, env).messages.create("example.test", message), 401);
		await rejected(() => client(writer.secret, env).messages.create("example.test", mimeBatch), 401);
	}
	const deadline = Date.now() + 25000;
	let afterSchedule;
	while (Date.now() < deadline) {
		afterSchedule = (await api("GET", `/api/v1/environments/${env}/messages`)).messages;
		if (afterSchedule.length >= 11) break;
		await new Promise((resolve) => setTimeout(resolve, 250));
	}
	assert.equal(afterSchedule.length, 11, "Scheduled personalized batches were not captured exactly once.");
	for (const subject of [
		"Scheduled batch Alice",
		"Scheduled batch Bob",
		"Scheduled MIME Batch Alice MIME",
		"Scheduled MIME Batch Bob MIME",
	]) {
		assert.ok(
			afterSchedule.some((item) => item.Subject === subject),
			`Missing scheduled capture ${subject}.`,
		);
	}
	for (const [kind, name, email, otherEmail, city, id] of [
		["batch", "Alice", "alice@example.test", "bob@example.test", "Riyadh", "1"],
		["batch", "Bob", "bob@example.test", "alice@example.test", "Jeddah", "2"],
		["mime", "Alice MIME", "alice@example.test", "bob@example.test", "Riyadh", "1"],
		["mime", "Bob MIME", "bob@example.test", "alice@example.test", "Jeddah", "2"],
	]) {
		const subject = kind === "batch" ? `Scheduled batch ${name}` : `Scheduled MIME Batch ${name}`;
		const entry = afterSchedule.find((item) => item.Subject === subject);
		const detail = await api("GET", `/api/v1/environments/${env}/messages/${entry.ID}`);
		assert.equal(detail.To.length, 1);
		assert.equal(detail.To[0].Address, email);
		assert.equal(detail.Bcc.length, 1);
		assert.equal(detail.Attachments.length, 1);
		assert.deepEqual(detail.Tags, [kind === "batch" ? "scheduled-batch" : "scheduled-mime"]);
		if (kind === "batch") {
			assert.equal(detail.CaptureMetadata.identifier, id);
			assert.match(detail.Text, new RegExp(`Hello ${name} from ${city}`));
		} else {
			assert.equal(detail.CaptureMetadata.origin, name);
			assert.equal(detail.CaptureMetadata.city, `sdk-${city}`);
			assert.match(detail.Text, new RegExp(`Hello ${name} from ${city}`));
		}
		const rawResponse = await fetch(origin + `/api/v1/environments/${env}/messages/${entry.ID}/raw`, {
			headers: cookie ? { Cookie: cookie } : {},
		});
		assert.equal(rawResponse.status, 200);
		const raw = await rawResponse.text();
		assert.ok(
			!raw.includes(otherEmail) &&
				!raw.includes("blind@example.test") &&
				!raw.includes("private-alice") &&
				!raw.includes("private-bob") &&
				!raw.includes("private-mime-"),
			"Scheduled capture leaked recipient data.",
		);
		const part = await fetch(
			origin +
				`/api/v1/environments/${env}/messages/${entry.ID}/part/${encodeURIComponent(detail.Attachments[0].PartID)}`,
			{ headers: cookie ? { Cookie: cookie } : {} },
		);
		assert.equal(part.status, 200);
		assert.deepEqual(
			Buffer.from(await part.arrayBuffer()),
			kind === "batch" ? Buffer.from("synthetic batch attachment") : Buffer.from([0, 1, 2, 254, 255]),
		);
	}
	assert.ok(!afterSchedule.some((item) => item.Subject === "Scheduled cancellation fixture"));
	assert.equal((await api("GET", `/api/v1/environments/${env}/scheduled-emails`)).scheduled.length, 0);
	await new Promise((resolve) => setTimeout(resolve, 1100));
	assert.equal(
		(await api("GET", `/api/v1/environments/${other}/messages`)).messages.length,
		0,
		"Capture escaped its environment.",
	);
	assert.equal(
		(await api("GET", `/api/v1/environments/${env}/messages`)).messages.length,
		11,
		"Denied request captured a message.",
	);
	console.log(
		JSON.stringify({
			result: "PASS",
			mode,
			sdkVersion: version,
			checks: [
				"template reference and name",
				"variable precedence",
				"local text fallback",
				"individualized recipient captures",
				"personalized MIME and header precedence",
				"MIME header and form metadata",
				"scheduled batch, cancellation and past-time behavior",
				"attachments and recipients",
				"scope and credentials",
				"no external delivery",
			],
		}),
	);
}
main().catch((error) => {
	console.error(error.message);
	process.exitCode = 1;
});
