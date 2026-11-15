// Run only inside the disposable, network-isolated verifier.
const assert = require("node:assert/strict");
const path = require("node:path");

if (process.env.DEVLAB_SMS_RETENTION_FIXTURE !== "1") throw new Error("Use the isolated retention verifier.");
const sdk = path.join("/sdk", "node_modules", "twilio");
assert.equal(require(path.join(sdk, "package.json")).version, "6.3.0");
const twilio = require(sdk);
const RequestClient = require(path.join(sdk, "lib", "base", "RequestClient"));
const account = "AC00000000000000000000000000000001";
const secret = "synthetic-sms-retention-secret";
const transport = new RequestClient({ keepAlive: false });
const api = twilio(account, secret, {
	httpClient: {
		request(options) {
			const target = new URL(options.uri);
			assert.equal(target.origin, "https://api.twilio.com");
			assert.match(
				target.pathname,
				new RegExp(`^/2010-04-01/Accounts/${account}/Messages(?:\\.json|/SM[0-9a-f]{32}\\.json)$`),
			);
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
	const input = { from: "+15550001111", to: "+15552223333", body: "Synthetic private content" };
	const implicit = await api.messages.create(input);
	const retained = await api.messages.create({ ...input, contentRetention: "retain", addressRetention: "retain" });
	for (const [options, reason] of [
		[{ contentRetention: "discard" }, "ContentRetention=discard is not supported"],
		[{ addressRetention: "obfuscate" }, "AddressRetention=obfuscate is not supported"],
		[{ contentRetention: "invalid" }, "Invalid ContentRetention value"],
	]) {
		await assert.rejects(
			api.messages.create({ ...input, ...options }),
			(error) => error.status === 400 && error.message.includes(reason),
		);
	}
	assert.equal((await api.messages(implicit.sid).fetch()).body, input.body);
	assert.equal((await api.messages(retained.sid).fetch()).body, input.body);
	const captures = await api.messages.list({ limit: 10 });
	assert.deepEqual(new Set(captures.map((message) => message.sid)), new Set([implicit.sid, retained.sid]));
	console.log("PASS: SDK omitted/retain, explicit unsupported errors and unchanged captures");
}

main().catch((error) => {
	console.error(error.message);
	process.exitCode = 1;
});
