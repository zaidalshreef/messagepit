// Verify SDK request serialization without sending a network request.
const assert = require("node:assert/strict");
const path = require("node:path");

if (!process.env.TWILIO_SDK_DIR) throw new Error("Set TWILIO_SDK_DIR to an existing twilio package directory.");
const sdk = path.resolve(process.env.TWILIO_SDK_DIR);
assert.equal(require(path.join(sdk, "package.json")).version, "6.3.0");
const twilio = require(sdk);
const account = "AC00000000000000000000000000000001";
const requests = [];
const client = twilio(account, "synthetic-secret", {
	httpClient: {
		request(options) {
			const target = new URL(options.uri);
			assert.equal(target.origin, "https://api.twilio.com");
			assert.equal(target.pathname, `/2010-04-01/Accounts/${account}/Messages.json`);
			assert.equal(options.method.toLowerCase(), "post");
			requests.push(options.data);
			return Promise.resolve({ statusCode: 201, body: { sid: "MM00000000000000000000000000000001" } });
		},
	},
});

async function main() {
	const base = { from: "+15005550006", to: "+15005550009", body: "synthetic" };
	await client.messages.create({ ...base, sendAsMms: true });
	await client.messages.create({ ...base, sendAsMms: false });
	await client.messages.create({ ...base, sendAsMms: true, mediaUrl: ["https://example.test/media"] });
	assert.equal(requests[0].SendAsMms, "true");
	assert.equal(requests[1].SendAsMms, "false");
	assert.equal(requests[2].SendAsMms, "true");
	assert.deepEqual(requests[2].MediaUrl, ["https://example.test/media"]);
	process.stdout.write("SDK forced-MMS parameters: PASS (fake transport)\n");
}
main().catch((error) => {
	process.stderr.write(`${error.message}\n`);
	process.exitCode = 1;
});
