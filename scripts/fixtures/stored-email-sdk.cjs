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
const authorization = `Basic ${Buffer.from("api:synthetic-email-api-key").toString("base64")}`;

async function main() {
	assert.equal(version, "8.2.2");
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
		assert.equal(new URL(target, `${endpoint}/`).origin, endpoint);
		return request(method, target, ...args);
	};
	await client.messages.create("example.test", {
		from: "sender@example.test",
		to: ["one@example.test", "two@example.test"],
		subject: "Synthetic %recipient.name%",
		text: "Hello %recipient.name%",
		"recipient-variables": JSON.stringify({
			"one@example.test": { name: "One" },
			"two@example.test": { name: "Two" },
		}),
	});
	await client.messages.create("example.test", {
		to: "three@example.test",
		message: "From: sender@example.test\r\nTo: three@example.test\r\nSubject: Synthetic MIME\r\n\r\nMIME body",
	});
	const result = await client.events.get("example.test", { event: "accepted", limit: 100 });
	assert.equal(result.status, 200);
	assert.equal(result.items.length, 3);
	const recipients = new Set();
	const keys = new Set();
	for (const event of result.items) {
		assert.equal(event.event, "accepted");
		assert.ok(event.storage?.key);
		recipients.add(event.recipient);
		keys.add(event.storage.key);
		const url = `${endpoint}/v3/domains/example.test/messages/${encodeURIComponent(event.storage.key)}`;
		const response = await fetch(url, { headers: { authorization } });
		assert.equal(response.status, 200);
		assert.equal(response.headers.get("x-mim-devlab-simulation"), "true");
		assert.equal(response.headers.get("cache-control"), "no-store");
		const message = await response.json();
		assert.match(message.Subject, /^Synthetic/);
		assert.match(message["body-plain"], /^(Hello (One|Two)|MIME body)/);
		const inboxResponse = await fetch(`${ui}/api/v1/message/${encodeURIComponent(event.storage.key)}`);
		assert.equal(inboxResponse.status, 200);
		const inboxMessage = await inboxResponse.json();
		assert.equal(inboxMessage.ID, event.storage.key);
		assert.equal(inboxMessage.SourceDomain, "example.test");
		const wrongDomain = await fetch(url.replace("domains/example.test/", "domains/other.test/"), {
			headers: { authorization },
		});
		assert.equal(wrongDomain.status, 404);
	}
	assert.deepEqual([...recipients].sort(), ["one@example.test", "three@example.test", "two@example.test"]);
	assert.equal(keys.size, 3);
	const unauthorized = await fetch(`${endpoint}/v3/example.test/events`);
	assert.equal(unauthorized.status, 401);
	console.log(
		JSON.stringify({
			result: "PASS",
			sdkVersion: version,
			checks: [
				"multipart",
				"MIME",
				"event discovery",
				"per-capture keys",
				"stored read",
				"inbox source",
				"domain isolation",
				"authentication",
			],
		}),
	);
}

main().catch((error) => {
	console.error(error.message);
	process.exitCode = 1;
});
