// Run only inside the disposable, network-isolated verifier.
const assert = require("node:assert/strict");
const path = require("node:path");

if (process.env.DEVLAB_SMS_BODY_LIMIT_FIXTURE !== "1") throw new Error("Use the isolated body-limit verifier.");
const sdk = path.join("/sdk", "node_modules", "twilio");
assert.equal(require(path.join(sdk, "package.json")).version, "6.3.0");
const twilio = require(sdk);
const RequestClient = require(path.join(sdk, "lib", "base", "RequestClient"));
const account = "AC00000000000000000000000000000001";
const secret = "synthetic-sms-body-limit-secret";
const transport = new RequestClient({ keepAlive: false });
const api = twilio(account, secret, {
	httpClient: {
		request(options) {
			const target = new URL(options.uri);
			assert.equal(target.origin, "https://api.twilio.com");
			assert.match(target.pathname, new RegExp(`^/2010-04-01/Accounts/${account}/Messages(?:\\.json|/SM[0-9a-f]{32}\\.json)$`));
			assert.ok(["get", "post"].includes(options.method.toLowerCase()));
			options.uri = "http://127.0.0.1:8200" + target.pathname + target.search;
			return transport.request(options);
		},
	},
});

async function ready() {
	for (let attempt = 0; attempt < 120; attempt++) {
		try {
			if ((await fetch("http://127.0.0.1:8025/readyz")).ok) return;
		} catch {}
		await new Promise((resolve) => setTimeout(resolve, 250));
	}
	throw new Error("Disposable workspace did not become ready");
}

async function main() {
	await ready();
	const input = { from: "+15550001111", to: "+15552223333" };
	const expected = new Set();
	const assertUnpriced = (message) => {
		assert.equal(message.price, null);
		assert.equal(message.priceUnit, null);
	};
	for (const body of ["a".repeat(1600), "🙂".repeat(1600)]) {
		const message = await api.messages.create({ ...input, body });
		assert.equal(message.body, body);
		assertUnpriced(message);
		const fetched = await api.messages(message.sid).fetch();
		assert.equal(fetched.body, body);
		assertUnpriced(fetched);
		expected.add(message.sid);
	}
	for (const body of ["a".repeat(1601), "م".repeat(1601), "🙂".repeat(1601)]) {
		await assert.rejects(api.messages.create({ ...input, body }), (error) => error.status === 400 && error.code === 21617);
	}
	const captures = await api.messages.list({ limit: 10 });
	assert.deepEqual(new Set(captures.map((message) => message.sid)), expected);
	for (const message of captures) assertUnpriced(message);
	const updated = await api.messages([...expected][0]).update({ body: "" });
	assertUnpriced(updated);
	assert.equal(updated.body, "");
	console.log("PASS: SDK boundary, Unicode approximation, error shape and unpriced create/fetch/list/update");
}

main().catch((error) => {
	console.error(error.message);
	process.exitCode = 1;
});
