// Runs only in the verifier's isolated loopback network namespace.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const Mailgun = require("/sdk/node_modules/mailgun.js");
const FormData = require("/sdk/node_modules/form-data");
assert.equal(require("/sdk/node_modules/mailgun.js/package.json").version, "8.2.2");
const fixture = JSON.parse(fs.readFileSync("/exchange/fixture.json", "utf8"));
const origin = new URL(fixture.endpoint);
assert.equal(origin.protocol, "http:");
assert.equal(origin.hostname, "127.0.0.1");
assert.equal(origin.pathname, "/");
assert.equal(origin.username + origin.password + origin.search + origin.hash, "");
const client = new Mailgun(FormData).client({ username: "api", key: fixture.key, url: origin.origin });
const request = client.request.request.bind(client.request);
client.request.request = (method, target, ...args) => {
	const url = new URL(target, origin);
	assert.equal(url.origin, origin.origin);
	assert.ok(["/v3/example.test/messages", "/v3/example.test/messages.mime"].includes(url.pathname));
	return request(method, target, ...args);
};
async function main() {
	const options = { "o:require-tls": "yes", "o:skip-verification": "no", "o:dkim": "true" };
	await client.messages.create("example.test", {
		from: "sender@example.test",
		to: "recipient@example.test",
		subject: "SDK form",
		text: "Synthetic",
		...options,
	});
	await client.messages.create("example.test", {
		to: "recipient@example.test",
		message: "From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: SDK MIME\r\n\r\nSynthetic",
		...options,
	});
	await assert.rejects(() =>
		client.messages.create("example.test", {
			from: "sender@example.test",
			to: "recipient@example.test",
			subject: "Invalid",
			text: "Synthetic",
			"o:dkim": "invalid",
		}),
	);
	fs.writeFileSync("/exchange/done", "ok");
	console.log("Official SDK: multipart and MIME requested security and invalid-option rejection passed");
}
main().catch((error) => {
	console.error("SDK fixture failed:", error.message);
	process.exitCode = 1;
});
