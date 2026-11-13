// Uses the pinned Mailgun Node SDK in the disposable local verification network.
const fs = require("node:fs");
const Mailgun = require("/sdk/node_modules/mailgun.js");
const FormData = require("/sdk/node_modules/form-data");

(async () => {
	const input = JSON.parse(fs.readFileSync(0, "utf8"));
	const client = new Mailgun(FormData).client({ username: "api", key: input.token, url: "https://127.0.0.1" });
	try {
		const result = await client.messages.create("example.test", {
			from: "sender@example.test",
			to: "recipient@example.test",
			subject: "Synthetic Mailgun variables",
			text: "Synthetic SDK variable body",
			"o:tag": ["sdk-variable-qa", "sdk-variable-مرحبا"],
			"v:case-id": "sdk-mailgun-variable",
			"v:language": "مرحبا 😀",
			"h:X-Sdk-Trace": "sdk-custom-header",
			"h:List-Unsubscribe": "<mailto:unsubscribe@example.test>",
		});
		process.stdout.write(JSON.stringify({ success: true, messageId: result.id }));
	} catch (error) {
		process.stdout.write(JSON.stringify({ success: false, status: Number(error.status) || null }));
	}
})().catch(() => {
	process.stderr.write("Synthetic variable client setup failed\n");
	process.exitCode = 1;
});
