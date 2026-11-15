// Run only against the verifier's disposable network-isolated workspace.
const assert = require("node:assert/strict");
const path = require("node:path");

const sdk = process.env.MAILGUN_SDK_DIR;
if (!sdk || !path.isAbsolute(sdk)) throw new Error("Set the isolated SDK directory.");
const modules = path.join(sdk, "node_modules");
const Mailgun = require(path.join(modules, "mailgun.js", "CJS", "mailgun.node.cjs"));
const FormData = require(path.join(modules, "form-data"));
const version = require(path.join(modules, "mailgun.js", "package.json")).version;
const ui = "http://127.0.0.1:8025";
const endpoint = "http://127.0.0.1:8100";
const authorization = `Basic ${Buffer.from("api:synthetic-email-api-key").toString("base64")}`;

async function main() {
	assert.equal(version, "14.1.1");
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
		to: "original@example.test",
		subject: "Synthetic copy",
		text: "Original synthetic content",
	});
	const events = async () => {
		const response = await fetch(`${endpoint}/v3/example.test/events?event=accepted`, {
			headers: { authorization },
		});
		assert.equal(response.status, 200);
		return (await response.json()).items;
	};
	const source = (await events()).find((event) => event.recipient === "original@example.test");
	assert.ok(source?.storage?.key);
	const raw = async (id) => {
		const response = await fetch(`${ui}/api/v1/message/${encodeURIComponent(id)}/raw`);
		assert.equal(response.status, 200);
		return Buffer.from(await response.arrayBuffer());
	};
	const originalRaw = await raw(source.storage.key);
	const result = await client.messages.resendEmail(
		"example.test",
		source.storage.key,
		'"Copy, User" <copy@example.test>, copy@example.test',
	);
	assert.ok(result.id);
	const copied = (await events()).filter((event) => event.recipient === "copy@example.test");
	assert.equal(copied.length, 1);
	assert.notEqual(copied[0].storage.key, source.storage.key);
	assert.deepEqual(await raw(copied[0].storage.key), originalRaw);
	const inboxResponse = await fetch(`${ui}/api/v1/message/${encodeURIComponent(copied[0].storage.key)}`);
	assert.equal(inboxResponse.status, 200);
	const message = await inboxResponse.json();
	assert.deepEqual(message.LocalCopyRecipients, ["copy@example.test"]);
	assert.equal(message.To[0].Address, "original@example.test");
	console.log(
		JSON.stringify({
			result: "PASS",
			sdkVersion: version,
			checks: ["SDK local copy", "new envelope", "original MIME"],
		}),
	);
}

main().catch((error) => {
	console.error(error.message);
	process.exitCode = 1;
});
