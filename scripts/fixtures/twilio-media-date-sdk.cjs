// Check the real SDK's filter encoding with a fake transport; never use a network.
const assert = require("node:assert/strict");
const path = require("node:path");

if (!process.env.TWILIO_SDK_DIR) throw new Error("Set TWILIO_SDK_DIR to an existing twilio package directory.");
const sdk = path.resolve(process.env.TWILIO_SDK_DIR);
assert.equal(require(path.join(sdk, "package.json")).version, "6.3.0");
const twilio = require(sdk);
const account = "AC00000000000000000000000000000001";
const message = "MM00000000000000000000000000000001";
const requests = [];
const client = twilio(account, "synthetic-secret", {
	httpClient: {
		request(options) {
			const target = new URL(options.uri);
			assert.equal(target.origin, "https://api.twilio.com");
			assert.equal(target.pathname, `/2010-04-01/Accounts/${account}/Messages/${message}/Media.json`);
			assert.equal(options.method.toLowerCase(), "get");
			requests.push(options.params);
			return Promise.resolve({ statusCode: 200, body: { media_list: [], next_page_uri: null } });
		},
	},
});

async function main() {
	await client.messages(message).media.page({
		dateCreated: new Date("2024-01-10T01:30:00+03:00"),
		dateCreatedBefore: new Date("2024-01-11T00:00:00Z"),
		dateCreatedAfter: new Date("2024-01-09T00:00:00Z"),
		pageSize: 2,
	});
	assert.deepEqual(requests, [
		{
			DateCreated: "2024-01-09T22:30:00Z",
			"DateCreated<": "2024-01-11T00:00:00Z",
			"DateCreated>": "2024-01-09T00:00:00Z",
			PageSize: 2,
		},
	]);
	process.stdout.write("SDK media-date parameters: PASS (fake transport)\n");
}
main().catch((error) => {
	process.stderr.write(`${error.message}\n`);
	process.exitCode = 1;
});
