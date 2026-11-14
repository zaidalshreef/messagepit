// Run only in a disposable, network-isolated local simulator.
const assert = require("node:assert/strict");
const path = require("node:path");

if (process.env.DEVLAB_SMS_FEEDBACK_FIXTURE !== "1") throw new Error("Use an isolated feedback fixture.");
const sdk = path.join("/sdk", "node_modules", "twilio");
assert.equal(require(path.join(sdk, "package.json")).version, "6.3.0");
const twilio = require(sdk);
const RequestClient = require(path.join(sdk, "lib", "base", "RequestClient"));
const account = "AC00000000000000000000000000000001";
const secret = "synthetic-feedback-secret";
const origin = "http://127.0.0.1:8200";
const transport = new RequestClient({ keepAlive: false });
const api = twilio(account, secret, {
	httpClient: {
		request(options) {
			const target = new URL(options.uri);
			assert.equal(target.origin, "https://api.twilio.com");
			assert.match(
				target.pathname,
				new RegExp(`^/2010-04-01/Accounts/${account}/Messages(?:\\.json|/SM[0-9a-f]{32}/Feedback\\.json)$`),
			);
			options.uri = origin + target.pathname + target.search;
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

async function readCapture(id) {
	const response = await fetch(`http://127.0.0.1:8025/api/v1/sms/message/${id}`);
	assert.equal(response.status, 200);
	return response.json();
}

async function main() {
	await ready();
	const input = { from: "+15550001111", to: "+15552223333", body: "Synthetic code 123456" };
	const enabled = await api.messages.create({ ...input, provideFeedback: true });
	assert.equal((await readCapture(enabled.sid)).Feedback, "unconfirmed");
	const result = await api.messages(enabled.sid).feedback.create({ outcome: "confirmed" });
	assert.equal(result.accountSid, account);
	assert.equal(result.messageSid, enabled.sid);
	assert.equal(result.outcome, "confirmed");
	assert.ok(result.dateCreated instanceof Date && !Number.isNaN(result.dateCreated.valueOf()));
	assert.equal((await readCapture(enabled.sid)).Feedback, "confirmed");
	const repeated = await api.messages(enabled.sid).feedback.create({ outcome: "confirmed" });
	assert.equal(repeated.dateCreated.valueOf(), result.dateCreated.valueOf());
	const disabled = await api.messages.create({ ...input, provideFeedback: false });
	await assert.rejects(
		api.messages(disabled.sid).feedback.create({ outcome: "confirmed" }),
		(error) => error.status === 404,
	);
	assert.equal((await readCapture(disabled.sid)).Feedback, undefined);
	console.log("SMS feedback SDK workflow passed in the isolated simulator");
}

main().catch((error) => {
	console.error(error);
	process.exitCode = 1;
});
