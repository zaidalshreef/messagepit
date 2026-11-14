// Run only in the network-isolated synthetic workspace created by its wrapper.
const assert = require("node:assert/strict");
const path = require("node:path");

const mode = process.argv[2];
const sdkPrefix = process.env.SENDGRID_SDK_DIR;
if (!["standalone", "open", "local"].includes(mode) || !sdkPrefix || !path.isAbsolute(sdkPrefix)) {
	throw new Error("A disposable mode and absolute SDK directory are required.");
}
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
			/* The disposable application is starting. */
		}
		if (attempt >= 90) throw new Error("Disposable workspace did not become ready.");
		await new Promise((resolve) => setTimeout(resolve, 500));
	}
	let cookie = "";
	if (mode === "local") {
		const response = await fetch(origin + "/auth/login", {
			method: "POST",
			redirect: "manual",
			headers: { Origin: origin, "Content-Type": "application/x-www-form-urlencoded" },
			body: new URLSearchParams({ username: "admin", password: "synthetic-email-admin-password" }),
		});
		assert.equal(response.status, 303, "Synthetic login failed.");
		cookie = response.headers.get("set-cookie")?.split(";", 1)[0] || "";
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
		assert.equal(response.status, expected, `Synthetic management request returned ${response.status}.`);
		const text = await response.text();
		return text ? JSON.parse(text) : null;
	}
	let env = "",
		other = "",
		writer,
		viewer;
	if (mode !== "standalone") {
		const group = await api("POST", "/api/v1/groups", { name: "Synthetic JSON scheduling" }, 201);
		const environments = [];
		for (const name of ["Allowed", "Other"]) {
			const project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name }, 201);
			environments.push((await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0].id);
		}
		[env, other] = environments;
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
	}
	const base = mode === "standalone" ? "/api/v1" : `/api/v1/environments/${env}`;
	const client = new Client();
	const setLocalKey = (secret) => {
		client.setApiKey(secret);
		client.setDefaultRequest("baseUrl", captureOrigin + "/");
	};
	setLocalKey(writer?.secret || "SG.synthetic-test-key");
	if (mode === "open") client.setDefaultHeader("X-DevLab-Environment", env);
	const request = client.request.bind(client);
	client.request = (options, ...args) => {
		const target = new URL(options.url, client.defaultRequest.baseUrl);
		assert.equal(target.origin, captureOrigin, "SDK attempted a non-local host.");
		assert.equal(target.pathname, "/v3/mail/send", "SDK attempted an unexpected endpoint.");
		assert.equal(options.method, "POST", "SDK attempted an unexpected method.");
		return request(options, ...args);
	};
	mail.setClient(client);
	const now = Math.floor(Date.now() / 1000);
	const message = {
		from: "sender@example.test",
		subject: "Shared SDK subject",
		text: "Synthetic content",
		sendAt: now + 12,
		categories: ["sdk-scheduled"],
		personalizations: [
			{
				to: "future@example.test",
				bcc: "blind@example.test",
				subject: "SDK future",
				customArgs: { scenario: "sdk-schedule" },
			},
			{ to: "immediate@example.test", subject: "SDK immediate", sendAt: now - 60 },
			{ to: "canceled@example.test", subject: "SDK canceled", sendAt: now + 300 },
		],
	};
	const rejected = async (candidate, expected) => {
		let status;
		try {
			await mail.send(candidate);
		} catch (error) {
			status = error.code;
		}
		assert.equal(status, expected, "Invalid or unauthorized scheduled request was not rejected.");
	};
	await rejected({ ...message, sendAt: now + 73 * 3600 }, 400);
	const noContent = {
		...message,
		text: undefined,
		sendAt: undefined,
		personalizations: [{ to: "empty@example.test" }],
	};
	await rejected(noContent, 400);
	await rejected({ ...noContent, sendAt: now + 300 }, 400);
	const duplicateRecipient = {
		...message,
		sendAt: undefined,
		personalizations: [{ to: "duplicate@example.test", cc: "DUPLICATE@example.test" }],
	};
	await rejected(duplicateRecipient, 400);
	await rejected({ ...duplicateRecipient, sendAt: now + 300 }, 400);
	if (viewer) {
		setLocalKey(viewer.secret);
		await rejected(message, 401);
		setLocalKey(writer.secret);
	}
	assert.equal((await api("GET", base + "/messages")).messages.length, 0, "Rejected request left a capture.");
	assert.equal(
		(await api("GET", base + "/scheduled-emails")).scheduled.length,
		0,
		"Rejected request left queued work.",
	);
	const [response] = await mail.send(message);
	assert.equal(response.statusCode, 202, "Mixed SDK schedule was not accepted.");
	let queued = (await api("GET", base + "/scheduled-emails")).scheduled;
	assert.equal(queued.length, 2, "Expected two scheduled groups.");
	assert.deepEqual(
		(await api("GET", base + "/messages")).messages.map((item) => item.Subject),
		["SDK immediate"],
	);
	if (other) {
		assert.equal((await api("GET", `/api/v1/environments/${other}/scheduled-emails`)).scheduled.length, 0);
	}
	const canceled = queued.find((item) => item.subject === "SDK canceled");
	assert.ok(canceled, "Cancelable SDK group was not found.");
	await api("DELETE", base + "/scheduled-emails/" + canceled.id, undefined, 204);
	if (writer) {
		await api("DELETE", base + "/tokens/" + writer.token.id, undefined, 204);
		await rejected(message, 401);
	}
	const deadline = Date.now() + 25000;
	let records;
	for (;;) {
		queued = (await api("GET", base + "/scheduled-emails")).scheduled;
		records = (await api("GET", base + "/messages")).messages;
		if (queued.length === 0 && records.length === 2) break;
		if (Date.now() >= deadline) throw new Error("SDK scheduled capture did not release.");
		await new Promise((resolve) => setTimeout(resolve, 250));
	}
	assert.deepEqual(records.map((item) => item.Subject).sort(), ["SDK future", "SDK immediate"]);
	const future = records.find((item) => item.Subject === "SDK future");
	const detailPath = mode === "standalone" ? `/api/v1/message/${future.ID}` : `${base}/messages/${future.ID}`;
	const detail = await api("GET", detailPath);
	assert.equal(detail.CaptureMetadata.scenario, "sdk-schedule");
	assert.ok(detail.Bcc.some((item) => item.Address === "blind@example.test"));
	assert.ok(detail.Tags.includes("sdk-scheduled"));
	if (writer) {
		writer = await api(
			"POST",
			`${base}/tokens`,
			{ name: "Charset writer", role: "developer", ttl_seconds: 3600 },
			201,
		);
		setLocalKey(writer.secret);
	}
	const charsetMessage = {
		from: "sender@example.test",
		to: "charset@example.test",
		subject: "SDK charset",
		content: [{ type: "text/plain; charset=iso-8859-1", value: "Café synthetic" }],
	};
	await rejected({ ...charsetMessage, content: [{ ...charsetMessage.content[0], value: "🙂" }] }, 400);
	assert.equal((await mail.send(charsetMessage))[0].statusCode, 202, "Charset request was not accepted.");
	const charsetRecord = (await api("GET", base + "/messages")).messages.find(
		(item) => item.Subject === "SDK charset",
	);
	assert.ok(charsetRecord, "Charset capture was not found.");
	const charsetPath =
		mode === "standalone" ? `/api/v1/message/${charsetRecord.ID}` : `${base}/messages/${charsetRecord.ID}`;
	const charsetDetail = await api("GET", charsetPath);
	assert.ok(charsetDetail.Text.includes("Café synthetic"), "Charset capture corrupted its text.");
	console.log(
		JSON.stringify({
			result: "PASS",
			mode,
			sdkVersion: version,
			checks: [
				"mixed schedule",
				"overrides",
				"cancellation",
				"release",
				"metadata",
				"recipient privacy",
				"scope",
				"invalid and unauthorized requests",
				"content required without a template",
				"lossless text charset capture",
				"duplicate recipient rejection",
			],
		}),
	);
}

main().catch((error) => {
	console.error(error.message);
	process.exitCode = 1;
});
