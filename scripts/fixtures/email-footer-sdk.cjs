// Run only in the isolated disposable workspace created by the verifier.
const assert = require("node:assert/strict");
const path = require("node:path");

if (process.env.DEVLAB_EMAIL_FOOTER_FIXTURE !== "1") throw new Error("Use the disposable footer verifier.");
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
	assert.equal(target.origin, captureOrigin, "Unexpected SDK host");
	assert.equal(target.pathname, "/v3/mail/send", "Unexpected SDK operation");
	assert.equal(options.method, "POST", "Unexpected SDK method");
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
		to: "recipient@example.test",
		subject: "Synthetic footer SDK",
		text: "Synthetic text",
		html: "<html><body><p>Synthetic HTML</p></body></html>",
		mailSettings: { footer: { enable: true, text: "Footer text", html: "<p>تذييل</p>" } },
	};
	const [response] = await mail.send(message);
	assert.equal(response.statusCode, 202);
	const list = await (await fetch(origin + "/api/v1/messages")).json();
	assert.equal(list.messages.length, 1);
	const detail = await (await fetch(origin + "/api/v1/message/" + list.messages[0].ID)).json();
	assert.match(detail.Text, /Synthetic text\nFooter text/);
	assert.match(detail.HTML, /<p>Synthetic HTML<\/p><p>تذييل<\/p><\/body>/);
	message.mailSettings.footer.enable = false;
	message.mailSettings.footer.text = "disabled footer";
	await mail.send(message);
	const all = await (await fetch(origin + "/api/v1/messages")).json();
	assert.equal(all.messages.length, 2);
	for (const item of all.messages) {
		const captured = await (await fetch(origin + "/api/v1/message/" + item.ID)).json();
		assert.ok(!captured.Text.includes("disabled footer"));
	}
	message.mailSettings.footer.enable = "yes";
	await assert.rejects(mail.send(message), (error) => /boolean expected for `footer\.enable`/.test(error.message));
	assert.equal((await (await fetch(origin + "/api/v1/messages")).json()).messages.length, 2);
	console.log("PASS: local SDK footer capture, disabled footer and client-side malformed-setting rejection");
}

main().catch((error) => {
	console.error(error.message);
	process.exitCode = 1;
});
