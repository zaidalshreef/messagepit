// Run only against the verifier's disposable network-isolated workspace.
const assert = require("node:assert/strict");
const path = require("node:path");
const sdk = process.env.MAILGUN_SDK_DIR;
if (!sdk || !path.isAbsolute(sdk)) throw new Error("Set the isolated SDK directory.");
const Mailgun = require(path.join(sdk, "node_modules", "mailgun.js"));
const FormData = require(path.join(sdk, "node_modules", "form-data"));
const version = require(path.join(sdk, "node_modules", "mailgun.js", "package.json")).version;
const ui = "http://127.0.0.1:8025";
const endpoint = "http://127.0.0.1:8100";

async function main() {
	for (let attempt = 0; ; attempt++) {
		try {
			if ((await fetch(`${ui}/readyz`)).ok) break;
		} catch {
			// The disposable service is starting.
		}
		if (attempt >= 90) throw new Error("Disposable workspace did not become ready.");
		await new Promise((resolve) => setTimeout(resolve, 250));
	}
	const client = new Mailgun(FormData).client({ username: "api", key: "synthetic-email-api-key", url: endpoint });
	const request = client.request.request.bind(client.request);
	client.request.request = (method, target, ...args) => {
		const url = new URL(target, `${endpoint}/`);
		assert.equal(url.origin, endpoint);
		assert.ok(["/v3/example.test/messages", "/v3/example.test/messages.mime"].includes(url.pathname));
		return request(method, target, ...args);
	};
	const options = { "o:tracking": "yes", "o:tracking-opens": "no", "o:tracking-clicks": "htmlonly" };
	await client.messages.create("example.test", {
		from: "sender@example.test",
		to: "recipient@example.test",
		subject: "Synthetic form",
		text: "Original form content",
		...options,
	});
	await client.messages.create("example.test", {
		to: "recipient@example.test",
		message:
			"From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Synthetic MIME\r\n\r\nOriginal MIME content",
		...options,
	});
	const listing = await fetch(`${ui}/api/v1/messages`);
	assert.equal(listing.status, 200);
	const { messages } = await listing.json();
	assert.equal(messages.length, 2);
	for (const item of messages) {
		const response = await fetch(`${ui}/api/v1/message/${item.ID}`);
		assert.equal(response.status, 200);
		const detail = await response.json();
		assert.deepEqual(detail.Tracking, { global: "enabled", opens: false, links: "html-only" });
		assert.match(detail.Text, /Original (form|MIME) content/);
	}
	console.log(
		JSON.stringify({
			result: "PASS",
			sdkVersion: version,
			checks: ["multipart", "MIME", "requested settings", "original content"],
		}),
	);
}

main().catch((error) => {
	console.error(error.message);
	process.exitCode = 1;
});
