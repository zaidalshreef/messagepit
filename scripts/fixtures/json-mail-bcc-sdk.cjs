// Run only in the isolated disposable workspace created by the verifier.
const assert = require("node:assert/strict");
const path = require("node:path");

if (process.env.DEVLAB_EMAIL_BCC_FIXTURE !== "1") throw new Error("Use a disposable, network-isolated workspace.");
const sdk = path.join("/sdk", "node_modules", "@sendgrid", "mail");
assert.equal(require(path.join(sdk, "package.json")).version, "8.1.6");
const mail = require(sdk);
const { Client } = require("/sdk/node_modules/@sendgrid/client");
const origin = "http://127.0.0.1:8025";
const captureOrigin = "http://127.0.0.1:8100";
const client = new Client();
client.setApiKey("SG.synthetic-email-footer-key");
client.setDefaultRequest("baseUrl", captureOrigin + "/");
const request = client.request.bind(client);
client.request = (options, ...args) => {
	const target = new URL(options.url, client.defaultRequest.baseUrl);
	assert.equal(target.origin, captureOrigin);
	assert.equal(target.pathname, "/v3/mail/send");
	assert.equal(options.method, "POST");
	return request(options, ...args);
};
mail.setClient(client);

async function main() {
	for (let attempt = 0; ; attempt++) {
		try {
			if ((await fetch(origin + "/readyz")).ok) break;
		} catch {}
		if (attempt >= 120) throw new Error("Disposable workspace did not become ready");
		await new Promise((resolve) => setTimeout(resolve, 250));
	}
	const message = {
		from: "sender@example.test",
		subject: "Synthetic SDK blind copy",
		text: "Synthetic text",
		personalizations: [{ to: [{ email: "first@example.test" }] }, { to: [{ email: "second@example.test" }] }],
		mailSettings: { bcc: { enable: true, email: "audit@example.test" } },
	};
	assert.equal((await mail.send(message))[0].statusCode, 202);
	const list = await (await fetch(origin + "/api/v1/messages")).json();
	assert.equal(list.messages.length, 2);
	for (const item of list.messages) {
		const captured = await (await fetch(origin + "/api/v1/message/" + item.ID)).json();
		const blind = (captured.Bcc || []).map((recipient) => recipient.Address);
		assert.deepEqual(blind, captured.To[0].Address === "first@example.test" ? ["audit@example.test"] : []);
	}
	message.mailSettings.bcc.enable = false;
	assert.equal((await mail.send(message))[0].statusCode, 202);
	const disabledList = await (await fetch(origin + "/api/v1/messages")).json();
	assert.equal(disabledList.messages.length, 4);
	const firstIDs = new Set(list.messages.map((item) => item.ID));
	for (const item of disabledList.messages.filter((candidate) => !firstIDs.has(candidate.ID))) {
		const captured = await (await fetch(origin + "/api/v1/message/" + item.ID)).json();
		assert.deepEqual(captured.Bcc || [], []);
	}
	message.mailSettings = { bcc: { enable: true, email: "audit@example.test" }, sandboxMode: { enable: true } };
	assert.equal((await mail.send(message))[0].statusCode, 200);
	assert.equal((await (await fetch(origin + "/api/v1/messages")).json()).messages.length, 4);
	message.mailSettings.bcc.email = "first@example.test";
	await assert.rejects(mail.send(message), (error) => error.code === 400);
	assert.equal((await (await fetch(origin + "/api/v1/messages")).json()).messages.length, 4);
	console.log(
		"PASS: local SDK blind-copy setting, first personalization, disabled setting, validation-only mode and duplicate rejection",
	);
}

main().catch((error) => {
	console.error(error.message);
	process.exitCode = 1;
});
