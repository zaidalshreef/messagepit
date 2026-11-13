// Uses the pinned official Postmark SDK in the network-disabled local verifier.
const fs = require("node:fs");
const { ServerClient } = require("/sdk/node_modules/postmark");

(async () => {
	const input = JSON.parse(fs.readFileSync(0, "utf8"));
	const client = new ServerClient(input.token, { requestHost: "127.0.0.1", useHttps: true });
	const message = {
		From: "QA <sender@example.test>",
		To: "visible@example.test",
		Bcc: "blind@example.test",
		Subject: "Synthetic Postmark SDK",
		TextBody: "Synthetic Postmark body مرحبا",
		Tag: "sdk-tag-مرحبا / <literal>",
		Metadata: { scenario: "sdk-metadata-check", "client-id": "synthetic-user" },
		Headers: [{ Name: "X-Synthetic", Value: "sdk" }],
		Attachments: [{ Name: "report.bin", Content: "AAEC/v8=", ContentType: "application/octet-stream" }],
	};
	try {
		const single = await client.sendEmail(message);
		const batch = await client.sendEmailBatch([
			{ ...message, Subject: "Synthetic Postmark batch one" },
			{ ...message, To: "invalid", Subject: "Synthetic Postmark batch invalid" },
			{ ...message, Subject: "Synthetic Postmark batch two" },
		]);
		process.stdout.write(JSON.stringify({ success: true, single, batch }));
	} catch (error) {
		process.stdout.write(
			JSON.stringify({ success: false, status: Number(error.statusCode || error.status) || null }),
		);
	}
})().catch(() => {
	process.stderr.write("Synthetic Postmark client setup failed\n");
	process.exitCode = 1;
});
