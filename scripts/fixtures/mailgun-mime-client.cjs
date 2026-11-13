// Uses the pinned Mailgun Node SDK inside the isolated local verification network.
const fs = require("node:fs");
const Mailgun = require("/sdk/node_modules/mailgun.js");
const FormData = require("/sdk/node_modules/form-data");

(async () => {
	const input = JSON.parse(fs.readFileSync(0, "utf8"));
	const client = new Mailgun(FormData).client({ username: "api", key: input.token, url: "https://127.0.0.1" });
	const message = [
		"From: sender@example.test",
		"To: visible@example.test",
		"Bcc: blind@example.test",
		"Message-ID: <sdk-mime@example.test>",
		"Subject: Synthetic SDK MIME",
		"X-Synthetic: mime-original",
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=utf-8",
		"",
		"Synthetic MIME body مرحبا",
		"",
	].join("\r\n");
	try {
		const result = await client.messages.create("example.test", {
			to: ["visible@example.test", "blind@example.test"],
			message,
			"o:tag": ["sdk-mime-qa", "sdk-mime-مرحبا"],
			"h:X-Synthetic": "mime-form",
			"h:Reply-To": "reply@example.test",
		});
		process.stdout.write(JSON.stringify({ success: true, messageId: result.id }));
	} catch (error) {
		process.stdout.write(JSON.stringify({ success: false, status: Number(error.status) || null }));
	}
})().catch(() => {
	process.stderr.write("Synthetic MIME client setup failed\n");
	process.exitCode = 1;
});
