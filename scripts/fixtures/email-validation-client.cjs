// Run only against the disposable, network-isolated workspace in the verifier.
const assert = require("node:assert/strict");
const { ServerClient } = require("/sdk/node_modules/postmark");
const { version } = require("/sdk/node_modules/postmark/package.json");

const origin = "http://127.0.0.1:8100";
const mailbox = "http://127.0.0.1:8025/api/v1/messages";
const message = { From: "sender@example.test", To: "recipient@example.test", Subject: "Synthetic", TextBody: "Test" };

async function main() {
	for (let attempt = 0; ; attempt++) {
		try {
			if (
				(await fetch("http://127.0.0.1:8025/readyz")).ok &&
				(await fetch(origin + "/v3/mail/send")).status === 405
			)
				break;
		} catch {
			// The disposable application is starting.
		}
		if (attempt >= 90) throw new Error("Application did not become ready");
		await new Promise((resolve) => setTimeout(resolve, 500));
	}
	const client = (token, validate = false) =>
		new ServerClient(token, {
			requestHost: "127.0.0.1:8100",
			useHttps: false,
			fetch: (url, options) => {
				const target = new URL(url);
				assert.equal(target.origin, origin, "Client attempted a non-local host");
				assert.ok(["/email", "/email/batch", "/email/withTemplate"].includes(target.pathname));
				return fetch(url, {
					...options,
					headers: { ...options.headers, ...(validate ? { "X-DevLab-Validate-Only": "true" } : {}) },
				});
			},
		});
	const testClient = client("POSTMARK_API_TEST");
	assert.equal((await testClient.sendEmail(message)).ErrorCode, 0);
	const batch = await testClient.sendEmailBatch([message, { ...message, To: "invalid" }]);
	assert.deepEqual(
		batch.map((item) => item.ErrorCode),
		[0, 300],
	);
	await assert.rejects(
		testClient.sendEmailWithTemplate({ From: message.From, To: message.To, TemplateId: 1, TemplateModel: {} }),
		(err) => err.statusCode === 422,
	);
	assert.equal((await client("synthetic", true).sendEmail(message)).ErrorCode, 0);

	const headers = { "Content-Type": "application/json", "X-DevLab-Validate-Only": "true" };
	let response = await fetch(origin + "/v3/mail/send", {
		method: "POST",
		headers,
		body: JSON.stringify({
			from: { email: message.From },
			personalizations: [{ to: [{ email: message.To }] }],
			subject: message.Subject,
			content: [{ type: "text/plain", value: message.TextBody }],
		}),
	});
	assert.equal(response.status, 200);
	assert.equal(response.headers.get("X-MIM-DevLab-Validation-Only"), "true");

	for (const format of ["messages", "messages.mime"]) {
		const form = new FormData();
		form.set("to", message.To);
		if (format === "messages") {
			form.set("from", message.From);
			form.set("subject", message.Subject);
			form.set("text", message.TextBody);
		} else {
			form.set(
				"message",
				new Blob([`From: ${message.From}\r\nTo: ${message.To}\r\nSubject: Synthetic\r\n\r\nTest`]),
				"message.eml",
			);
		}
		form.set("o:deliverytime", new Date(Date.now() + 3600000).toUTCString());
		response = await fetch(`${origin}/v3/example.test/${format}`, {
			method: "POST",
			headers: { "X-DevLab-Validate-Only": "true" },
			body: form,
		});
		assert.equal(response.status, 200);
		assert.equal(response.headers.get("X-MIM-DevLab-Validation-Only"), "true");
		assert.equal(response.headers.get("X-MIM-DevLab-Scheduled-ID"), null);
	}
	assert.equal((await (await fetch(mailbox)).json()).total, 0, "Validation created an inbox message");
	assert.equal((await client("synthetic").sendEmail(message)).ErrorCode, 0);
	assert.equal((await (await fetch(mailbox)).json()).total, 1, "Normal capture did not work");
	process.stdout.write(`PASS: local validation clients; Postmark Node SDK ${version}\n`);
}

main().catch((err) => {
	process.stderr.write(`FAIL: ${err.message}\n`);
	process.exitCode = 1;
});
