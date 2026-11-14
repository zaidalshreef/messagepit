// Run only against the verifier's disposable network-isolated standalone workspace.
const assert = require("node:assert/strict");
const path = require("node:path");
const sdkPrefix = process.env.MAILGUN_SDK_DIR;
if (!sdkPrefix || !path.isAbsolute(sdkPrefix) || process.argv[2] !== "standalone") {
	throw new Error("Select the isolated standalone SDK fixture.");
}
const Mailgun = require(path.join(sdkPrefix, "node_modules", "mailgun.js"));
const FormData = require(path.join(sdkPrefix, "node_modules", "form-data"));
const version = require(path.join(sdkPrefix, "node_modules", "mailgun.js", "package.json")).version;
const origin = "http://127.0.0.1:8025";
const captureOrigin = "http://127.0.0.1:8100";

async function main() {
	for (let attempt = 0; ; attempt++) {
		try {
			if ((await fetch(origin + "/readyz")).ok) break;
		} catch {
			/* Starting. */
		}
		if (attempt >= 90) throw new Error("Disposable standalone workspace did not become ready.");
		await new Promise((resolve) => setTimeout(resolve, 500));
	}
	const api = async (method, target, expected = 200) => {
		const response = await fetch(origin + target, { method });
		assert.equal(response.status, expected, "Standalone management request failed.");
		const text = await response.text();
		return text ? JSON.parse(text) : null;
	};
	const client = new Mailgun(FormData).client({
		username: "api",
		key: "synthetic-email-api-key",
		url: captureOrigin,
	});
	const request = client.request.request.bind(client.request);
	client.request.request = (method, target, ...args) => {
		const url = new URL(target, captureOrigin + "/");
		assert.equal(url.origin, captureOrigin, "SDK attempted a non-local host.");
		assert.ok(["/v3/example.test/messages", "/v3/example.test/messages.mime"].includes(url.pathname));
		assert.equal(method.toLowerCase(), "post");
		return request(method, target, ...args);
	};
	const due = new Date(Date.now() + 10000).toUTCString();
	const recipients = JSON.stringify({
		"one@example.test": { name: "One" },
		"two@example.test": { name: "Two" },
	});
	const batch = {
		from: "sender@example.test",
		to: ["one@example.test", "two@example.test"],
		bcc: "blind@example.test",
		subject: "Standalone %recipient.name%",
		text: "Synthetic %recipient.name%",
		"recipient-variables": recipients,
		"o:tag": "scheduled-standalone",
		"o:deliverytime": due,
	};
	const raw = [
		"From: sender@example.test",
		"To: %recipient%",
		"Bcc: blind@example.test",
		"Subject: Standalone MIME %recipient.name%",
		"Content-Type: text/plain; charset=utf-8",
		"",
		"Synthetic %recipient.name%",
	].join("\r\n");
	const mime = { to: batch.to, message: raw, "recipient-variables": recipients, "o:deliverytime": due };
	await client.messages.create("example.test", batch);
	await client.messages.create("example.test", mime);
	await client.messages.create("example.test", {
		...batch,
		subject: "Standalone cancel %recipient.name%",
		"o:deliverytime": new Date(Date.now() + 300000).toUTCString(),
	});
	const pending = (await api("GET", "/api/v1/scheduled-emails")).scheduled;
	assert.equal(pending.length, 3);
	assert.equal(
		(await api("GET", "/api/v1/messages")).messages.length,
		0,
		"Scheduled messages appeared before their due time.",
	);
	const canceled = pending.find((item) => item.subject === "Standalone cancel One");
	assert.ok(canceled && canceled.count === 2);
	await api("DELETE", `/api/v1/scheduled-emails/${canceled.id}`, 204);
	const deadline = Date.now() + 25000;
	let messages;
	while (Date.now() < deadline) {
		messages = (await api("GET", "/api/v1/messages")).messages;
		if (messages.length >= 4) break;
		await new Promise((resolve) => setTimeout(resolve, 250));
	}
	assert.equal(messages.length, 4, "Standalone worker did not capture both batches exactly once.");
	for (const [subject, email, other] of [
		["Standalone One", "one@example.test", "two@example.test"],
		["Standalone Two", "two@example.test", "one@example.test"],
		["Standalone MIME One", "one@example.test", "two@example.test"],
		["Standalone MIME Two", "two@example.test", "one@example.test"],
	]) {
		const entry = messages.find((item) => item.Subject === subject);
		assert.ok(entry, `Missing scheduled capture ${subject}.`);
		const detail = await api("GET", `/api/v1/message/${entry.ID}`);
		assert.equal(detail.To.length, 1);
		assert.equal(detail.To[0].Address, email);
		assert.equal(detail.Bcc.length, 1);
		const response = await fetch(origin + `/api/v1/message/${entry.ID}/raw`);
		assert.equal(response.status, 200);
		const content = await response.text();
		assert.ok(
			!content.includes(other) && !content.includes("blind@example.test"),
			"Standalone capture leaked another recipient.",
		);
	}
	assert.equal((await api("GET", "/api/v1/scheduled-emails")).scheduled.length, 0);
	await new Promise((resolve) => setTimeout(resolve, 1100));
	assert.equal((await api("GET", "/api/v1/messages")).messages.length, 4, "Standalone worker duplicated a capture.");
	console.log(
		JSON.stringify({
			result: "PASS",
			mode: "standalone",
			sdkVersion: version,
			checks: [
				"both scheduled formats",
				"cancel",
				"recipient isolation",
				"background worker",
				"no external delivery",
			],
		}),
	);
}
main().catch((error) => {
	console.error(error.message);
	process.exitCode = 1;
});
