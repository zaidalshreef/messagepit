// Run only inside a disposable, network-isolated workspace.
const assert = require("node:assert/strict");
const path = require("node:path");

if (process.env.DEVLAB_SMS_DELETE_FIXTURE !== "1") throw new Error("Use an isolated workspace.");
const sdk = path.join("/sdk", "node_modules", "twilio");
assert.equal(require(path.join(sdk, "package.json")).version, "6.3.0");
const twilio = require(sdk);
const RequestClient = require(path.join(sdk, "lib", "base", "RequestClient"));
const account = "AC00000000000000000000000000000001";
const otherAccount = "AC00000000000000000000000000000002";
const secret = "synthetic-sms-delete-secret";
const captureOrigin = "http://127.0.0.1:8200";

function client(accountSID, password) {
	const transport = new RequestClient({ keepAlive: false });
	return twilio(accountSID, password, {
		httpClient: {
			request(options) {
				const target = new URL(options.uri);
				const collection = `/2010-04-01/Accounts/${accountSID}/Messages`;
				assert.equal(target.origin, "https://api.twilio.com", "Unexpected SDK host");
				assert.ok(target.pathname === `${collection}.json` || target.pathname.startsWith(`${collection}/`));
				assert.ok(["get", "post", "delete"].includes(options.method.toLowerCase()));
				options.uri = captureOrigin + target.pathname + target.search;
				return transport.request(options);
			},
		},
	});
}

async function main() {
	for (let attempt = 0; ; attempt++) {
		try {
			if ((await fetch("http://127.0.0.1:8025/readyz")).ok) break;
		} catch {}
		if (attempt >= 120) throw new Error("Disposable workspace did not become ready");
		await new Promise((resolve) => setTimeout(resolve, 250));
	}
	const api = client(account, secret);
	const body = "a".repeat(161);
	const message = await api.messages.create({ from: "+15550001111", to: "+15552223333", body });
	await assert.rejects(client(otherAccount, secret).messages(message.sid).remove(), (error) => error.status === 404);
	await assert.rejects(client(account, "wrong").messages(message.sid).remove(), (error) => error.status === 403);
	assert.equal((await api.messages(message.sid).fetch()).body, body);
	const redacted = await api.messages(message.sid).update({ body: "" });
	assert.equal(redacted.body, "");
	assert.equal(redacted.numSegments, "2");
	assert.equal((await api.messages(message.sid).fetch()).body, "");
	assert.equal((await api.messages.list({ limit: 10 }))[0].numSegments, "2");
	assert.equal(await api.messages(message.sid).remove(), true);
	await assert.rejects(api.messages(message.sid).fetch(), (error) => error.status === 404);
	await assert.rejects(api.messages(message.sid).remove(), (error) => error.status === 404);
	assert.equal((await api.messages.list({ limit: 10 })).length, 0);
	console.log("PASS: SDK SMS redaction, deletion, account boundary and bad credential");
}

main().catch((error) => {
	console.error(error.message);
	process.exitCode = 1;
});
