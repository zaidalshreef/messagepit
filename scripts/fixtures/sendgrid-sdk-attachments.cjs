// Run only against disposable workspaces on 8073/8173 (local) or 8074/8174 (open).
const assert = require("node:assert/strict");
const path = require("node:path");

const sdkPrefix = process.env.SENDGRID_SDK_DIR;
if (!sdkPrefix || !path.isAbsolute(sdkPrefix)) throw new Error("Set SENDGRID_SDK_DIR to the isolated SDK prefix.");
const mode = process.argv[2];
if (!["local", "open"].includes(mode)) throw new Error("Select local or open mode.");
const origin = mode === "local" ? "http://127.0.0.1:8073" : "http://127.0.0.1:8074";
const captureOrigin = mode === "local" ? "http://127.0.0.1:8173" : "http://127.0.0.1:8174";
const mail = require(path.join(sdkPrefix, "node_modules", "@sendgrid", "mail"));
const { Client } = require(path.join(sdkPrefix, "node_modules", "@sendgrid", "client"));
const binary = Buffer.from([0, 1, 2, 3, 254, 255, 10, 88]);
const png = Buffer.from(
	"iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVR4nGMQMgkDAAD4AJ3MaiF4AAAAAElFTkSuQmCC",
	"base64",
);

async function main() {
	let cookie = "";
	if (mode === "local") {
		const login = await fetch(origin + "/auth/login", {
			method: "POST",
			redirect: "manual",
			headers: { Origin: origin, "Content-Type": "application/x-www-form-urlencoded" },
			body: new URLSearchParams({
				username: "admin",
				password: "synthetic-sendgrid-admin-password",
				return_to: "/workspace",
			}),
		});
		assert.equal(login.status, 303, "Synthetic administrator login failed");
		cookie = login.headers.get("set-cookie")?.split(";", 1)[0] || "";
		assert.ok(cookie.startsWith("messagepit_session="), "Synthetic session was not issued");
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
		assert.equal(response.status, expected, `Synthetic API returned ${response.status}`);
		const text = await response.text();
		return text ? JSON.parse(text) : null;
	}
	const group = await api("POST", "/api/v1/groups", { name: `SendGrid attachments ${Date.now()}` }, 201);
	const projects = [];
	for (const name of ["SDK allowed", "SDK other"]) {
		const project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name }, 201);
		const environment = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
		projects.push({ project, environment });
	}
	const env = projects[0].environment.id;
	const other = projects[1].environment.id;
	let writer = null;
	let viewer = null;
	if (mode === "local") {
		writer = await api(
			"POST",
			`/api/v1/environments/${env}/tokens`,
			{ name: "Synthetic SDK writer", role: "developer", ttl_seconds: 3600 },
			201,
		);
		viewer = await api(
			"POST",
			`/api/v1/environments/${env}/tokens`,
			{ name: "Synthetic SDK viewer", role: "viewer", ttl_seconds: 3600 },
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
			assert.equal(target.origin, captureOrigin, "SDK attempted a non-local host");
			assert.equal(target.pathname, "/v3/mail/send", "SDK attempted an unexpected operation");
			assert.equal(options.method, "POST", "SDK attempted an unexpected method");
			return request(options, ...args);
		};
		mail.setClient(client);
		return mail;
	}
	const message = {
		from: "sender@example.test",
		to: "recipient@example.test",
		replyTo: { email: "reply@example.test", name: "فريق الدعم" },
		subject: "Synthetic SDK attachments",
		text: "Synthetic plain text",
		html: '<p>Synthetic HTML <img src="cid:synthetic-logo"></p>',
		attachments: [
			{ content: binary.toString("base64"), filename: "تقرير QA.bin" },
			{
				content: png.toString("base64"),
				filename: "logo.png",
				type: "image/png",
				disposition: "inline",
				contentId: "synthetic-logo",
			},
		],
	};
	const [result] = await sdk(writer?.secret).send(message);
	assert.equal(result.statusCode, 202, "SDK send was not accepted");
	const visible = await api("GET", `/api/v1/environments/${env}/messages`);
	const hidden = await api("GET", `/api/v1/environments/${other}/messages`);
	assert.equal(visible.messages.length, 1, "Expected one scoped capture");
	assert.equal(hidden.messages.length, 0, "Capture escaped into another environment");
	const id = visible.messages[0].ID;
	const record = await api("GET", `/api/v1/environments/${env}/messages/${id}`);
	assert.equal(record.Attachments.length, 1, "Expected one downloadable attachment");
	assert.equal(record.Inline.length, 1, "Expected one inline attachment");
	assert.equal(record.Attachments[0].FileName, "تقرير QA.bin", "Attachment filename changed");
	assert.equal(record.Attachments[0].ContentType, "application/octet-stream", "Default attachment type changed");
	assert.equal(record.Inline[0].ContentID, "synthetic-logo", "Inline content ID changed");
	assert.deepEqual(
		record.ReplyTo,
		[{ Name: "فريق الدعم", Address: "reply@example.test" }],
		"Single reply-to was lost",
	);
	for (const [part, expected] of [
		[record.Attachments[0], binary],
		[record.Inline[0], png],
	]) {
		const headers = mode === "local" ? { Authorization: `Bearer ${viewer.secret}` } : {};
		const url = origin + `/api/v1/environments/${env}/messages/${id}/part/${encodeURIComponent(part.PartID)}`;
		const response = await fetch(url, { headers });
		assert.equal(response.status, 200, "Authorized attachment download failed");
		assert.match(
			response.headers.get("content-disposition"),
			/^attachment;/i,
			"Scoped part was not forced to download",
		);
		assert.deepEqual(Buffer.from(await response.arrayBuffer()), expected, "Downloaded attachment bytes changed");
	}
	const inlineURL =
		origin +
		`/api/v1/environments/${env}/messages/${id}/part/${encodeURIComponent(record.Inline[0].PartID)}/preview`;
	const inline = await fetch(inlineURL, {
		headers: mode === "local" ? { Authorization: `Bearer ${viewer.secret}` } : {},
	});
	assert.equal(inline.status, 200, "Authorized inline preview failed");
	assert.equal(inline.headers.get("content-type"), "image/png", "Inline content type changed");
	assert.deepEqual(Buffer.from(await inline.arrayBuffer()), png, "Inline image bytes changed");
	if (mode === "local") {
		const denied = await fetch(
			origin +
				`/api/v1/environments/${other}/messages/${id}/part/${encodeURIComponent(record.Attachments[0].PartID)}`,
			{ headers: { Authorization: `Bearer ${viewer.secret}` } },
		);
		assert.equal(denied.status, 404, "Viewer reached another environment");
		let status;
		try {
			await sdk(viewer.secret).send(message);
		} catch (error) {
			status = error.code;
		}
		assert.equal(status, 401, "Viewer credential could send a capture");
	}
	let invalidStatus;
	try {
		await sdk(writer?.secret).send({ ...message, attachments: [{ filename: "bad.bin", content: "not-base64!" }] });
	} catch (error) {
		invalidStatus = error.code;
	}
	assert.equal(invalidStatus, 400, "Malformed attachment was not rejected by the listener");
	assert.equal(
		(await api("GET", `/api/v1/environments/${env}/messages`)).messages.length,
		1,
		"Rejected sends changed the capture count",
	);
	const personalized = {
		from: { email: "sender@example.test", name: "Default Sender" },
		subject: "Default subject",
		text: "Synthetic personalized message",
		headers: { "X-Trace": "global", "X-Shared": "common" },
		customArgs: { shared: "sdk-metadata-shared", override: "global", unsafe: "<img src=x onerror=alert(1)>" },
		replyToList: [
			{ email: "first-reply@example.test", name: "First" },
			{ email: "second-reply@example.test", name: "Second" },
		],
		personalizations: [
			{
				to: "one@example.test",
				subject: "رسالة خاصة",
				from: { email: "special@example.test", name: "فريق المختبر" },
				headers: { "x-trace": "one", "X-Only-One": "first" },
				customArgs: { override: "sdk-first-only", arabic: "تجربة" },
				bcc: [{ email: "blind-one@example.test", name: "فريق الاختبار" }],
			},
			{
				to: "two@example.test",
				headers: { "X-Only-Two": "second" },
				bcc: [{ email: "blind-two@example.test", name: "Second blind recipient" }],
			},
		],
	};
	assert.equal((await sdk(writer?.secret).send(personalized))[0].statusCode, 202);
	let messages = (await api("GET", `/api/v1/environments/${env}/messages`)).messages;
	assert.equal(
		messages.find((item) => item.To[0].Address === "one@example.test")?.Subject,
		"رسالة خاصة",
		"Per-recipient subject was lost",
	);
	assert.equal(
		messages.find((item) => item.To[0].Address === "two@example.test")?.Subject,
		"Default subject",
		"Default subject changed",
	);
	const one = messages.find((item) => item.To[0].Address === "one@example.test");
	const two = messages.find((item) => item.To[0].Address === "two@example.test");
	assert.deepEqual(
		one?.From,
		{ Name: "فريق المختبر", Address: "special@example.test" },
		"Per-recipient sender was lost",
	);
	assert.deepEqual(two?.From, { Name: "Default Sender", Address: "sender@example.test" }, "Default sender changed");
	const expectedReplies = [
		{ Name: "First", Address: "first-reply@example.test" },
		{ Name: "Second", Address: "second-reply@example.test" },
	];
	assert.deepEqual(one?.ReplyTo, expectedReplies, "Multiple reply-to addresses were lost");
	assert.deepEqual(two?.ReplyTo, expectedReplies, "Multiple reply-to addresses changed for another recipient");
	const firstBlind = [{ Name: "فريق الاختبار", Address: "blind-one@example.test" }];
	const secondBlind = [{ Name: "Second blind recipient", Address: "blind-two@example.test" }];
	assert.deepEqual(one?.Bcc, firstBlind, "First personalization lost its blind recipient");
	assert.deepEqual(two?.Bcc, secondBlind, "Blind recipients were mixed between personalizations");
	const oneDetail = await api("GET", `/api/v1/environments/${env}/messages/${one.ID}`);
	assert.deepEqual(oneDetail.Bcc, firstBlind, "Message details lost the blind recipient");
	assert.deepEqual(
		oneDetail.CaptureMetadata,
		{
			shared: "sdk-metadata-shared",
			override: "sdk-first-only",
			unsafe: "<img src=x onerror=alert(1)>",
			arabic: "تجربة",
		},
		"Personalized application metadata was lost",
	);
	const twoDetail = await api("GET", `/api/v1/environments/${env}/messages/${two.ID}`);
	assert.deepEqual(
		twoDetail.CaptureMetadata,
		{ shared: "sdk-metadata-shared", override: "global", unsafe: "<img src=x onerror=alert(1)>" },
		"Global application metadata changed for another personalization",
	);
	const metadataSearch = await api("GET", `/api/v1/environments/${env}/messages?query=sdk-first-only`);
	assert.deepEqual(
		metadataSearch.messages.map((item) => item.ID),
		[one.ID],
		"Metadata search mixed personalizations",
	);
	assert.equal((await api("GET", `/api/v1/environments/${other}/messages?query=sdk-first-only`)).messages.length, 0);
	const search = await api(
		"GET",
		`/api/v1/environments/${env}/messages?query=${encodeURIComponent("bcc:blind-one@example.test")}`,
	);
	assert.equal(search.messages.length, 1, "Blind-recipient search did not find exactly one message");
	assert.equal(search.messages[0].ID, one.ID, "Blind-recipient search found the wrong personalization");
	const readHeaders = mode === "local" ? { Authorization: `Bearer ${viewer.secret}` } : {};
	const rawResponse = await fetch(origin + `/api/v1/environments/${env}/messages/${one.ID}/raw`, {
		headers: readHeaders,
	});
	assert.equal(rawResponse.status, 200, "Authorized raw message was unavailable");
	const rawMessage = await rawResponse.text();
	assert.doesNotMatch(rawMessage, /(^|\r?\n)bcc\s*:/i, "Raw MIME exposed a Bcc header");
	assert.ok(
		!rawMessage.includes("blind-one@example.test") && !rawMessage.includes("blind-two@example.test"),
		"Raw MIME exposed a blind recipient",
	);
	const oneHeaders = await api("GET", `/api/v1/environments/${env}/messages/${one.ID}/headers`);
	const twoHeaders = await api("GET", `/api/v1/environments/${env}/messages/${two.ID}/headers`);
	assert.deepEqual(oneHeaders["X-Trace"], ["one"], "Per-recipient header did not override the default");
	assert.deepEqual(oneHeaders["X-Only-One"], ["first"], "First recipient lost its header");
	assert.equal(oneHeaders["X-Only-Two"], undefined, "First recipient received another recipient's header");
	assert.deepEqual(twoHeaders["X-Trace"], ["global"], "Default header changed for the second recipient");
	assert.deepEqual(twoHeaders["X-Only-Two"], ["second"], "Second recipient lost its header");
	assert.equal(twoHeaders["X-Only-One"], undefined, "Second recipient received another recipient's header");
	assert.deepEqual(twoHeaders["X-Shared"], ["common"], "Shared header was lost");
	if (mode === "local") {
		const viewerHeaders = { Authorization: `Bearer ${viewer.secret}` };
		const viewerMessage = await fetch(origin + `/api/v1/environments/${env}/messages/${one.ID}`, {
			headers: viewerHeaders,
		});
		assert.equal(viewerMessage.status, 200, "Viewer could not inspect authorized blind recipients");
		assert.deepEqual((await viewerMessage.json()).Bcc, firstBlind, "Viewer saw different blind recipients");
		assert.equal(
			(await fetch(origin + `/api/v1/environments/${other}/messages/${one.ID}`, { headers: viewerHeaders }))
				.status,
			404,
			"Viewer reached another environment's message",
		);
		assert.equal(
			(await fetch(origin + `/api/v1/environments/${env}/messages/${one.ID}/headers`, { headers: viewerHeaders }))
				.status,
			200,
		);
		assert.equal(
			(
				await fetch(origin + `/api/v1/environments/${other}/messages/${one.ID}/headers`, {
					headers: viewerHeaders,
				})
			).status,
			404,
		);
	}
	let invalidHeaderStatus;
	try {
		await sdk(writer?.secret).send({
			...personalized,
			personalizations: [
				personalized.personalizations[0],
				{ to: "invalid@example.test", headers: { Subject: "forged" } },
			],
		});
	} catch (error) {
		invalidHeaderStatus = error.code;
	}
	assert.equal(invalidHeaderStatus, 400, "Invalid later personalization was not rejected");
	assert.equal(
		(await api("GET", `/api/v1/environments/${env}/messages`)).messages.length,
		3,
		"Invalid headers caused partial capture",
	);
	for (const [label, options] of [
		["template", { templateId: "d-0123456789abcdef0123456789abcdef" }],
		["global schedule", { sendAt: 1893456000 }],
		[
			"substitutions",
			{
				personalizations: [
					{ to: "first@example.test" },
					{ to: "second@example.test", substitutions: { "-name-": "synthetic" } },
				],
			},
		],
		[
			"dynamic data",
			{
				templateId: "d-0123456789abcdef0123456789abcdef",
				personalizations: [
					{ to: "first@example.test" },
					{ to: "second@example.test", dynamicTemplateData: { name: "synthetic" } },
				],
			},
		],
		[
			"personalized schedule",
			{ personalizations: [{ to: "first@example.test" }, { to: "second@example.test", sendAt: 1893456000 }] },
		],
	]) {
		let unsupportedStatus;
		try {
			await sdk(writer?.secret).send({
				from: "sender@example.test",
				to: "recipient@example.test",
				subject: "Synthetic",
				text: "Hello -name-",
				...options,
			});
		} catch (error) {
			unsupportedStatus = error.code;
		}
		assert.equal(unsupportedStatus, 400, `Unsupported ${label} request was not rejected`);
	}
	assert.equal(
		(await api("GET", `/api/v1/environments/${env}/messages`)).messages.length,
		3,
		"Unsupported fields caused partial capture",
	);
	const noDefault = {
		from: "sender@example.test",
		text: "Synthetic personalized message",
		personalizations: [
			{ to: "three@example.test", subject: "Third subject" },
			{ to: "four@example.test", subject: "Fourth subject" },
		],
	};
	assert.equal((await sdk(writer?.secret).send(noDefault))[0].statusCode, 202);
	messages = (await api("GET", `/api/v1/environments/${env}/messages`)).messages;
	assert.equal(messages.find((item) => item.To[0].Address === "three@example.test")?.Subject, "Third subject");
	assert.equal(messages.find((item) => item.To[0].Address === "four@example.test")?.Subject, "Fourth subject");
	assert.equal((await api("GET", `/api/v1/environments/${other}/messages`)).messages.length, 0);
	assert.equal(
		(
			await sdk(writer?.secret).send({
				from: "sender@example.test",
				to: "unusual@example.test",
				subject: "Synthetic unusual SDK metadata",
				text: "Synthetic body",
				customArgs: { unusual: "before\u0000after" },
			})
		)[0].statusCode,
		202,
		"Unusual previously accepted arguments were rejected",
	);
	messages = (await api("GET", `/api/v1/environments/${env}/messages`)).messages;
	const unusual = messages.find((item) => item.To[0].Address === "unusual@example.test");
	const unusualDetail = await api("GET", `/api/v1/environments/${env}/messages/${unusual.ID}`);
	assert.equal(unusualDetail.CaptureMetadataUnavailable, true, "Unavailable metadata was not identified");
	assert.equal(unusualDetail.CaptureMetadata, undefined, "Unusual metadata was only partially represented");
	const unusualRaw = await fetch(origin + `/api/v1/environments/${env}/messages/${unusual.ID}/raw`, {
		headers: readHeaders,
	});
	assert.equal(unusualRaw.status, 200);
	assert.match(
		await unusualRaw.text(),
		/X-SMTPAPI:.*unique_args/i,
		"Unusual arguments were not retained in raw MIME",
	);
	console.log(
		`PASS: SendGrid Node SDK captures, blind recipients, personalized headers and metadata, unsupported-field rejection and ${mode} scope`,
	);
}

main().catch((error) => {
	console.error(error.message);
	process.exitCode = 1;
});
