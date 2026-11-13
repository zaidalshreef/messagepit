// Runs a transpiled copy of the selected Compass mailer in an isolated network.
const fs = require("node:fs");
const { pathToFileURL } = require("node:url");

(async () => {
	const input = JSON.parse(fs.readFileSync(0, "utf8"));
	process.env.EMAIL_TRANSPORT = "mailgun";
	process.env.EMAIL_MAILGUN_HOST = "127.0.0.1";
	process.env.EMAIL_MAILGUN_DOMAIN = "example.test";
	process.env.EMAIL_MAILGUN_API_KEY = input.token;
	const { default: getMailer } = await import(pathToFileURL("/fixture/app/mailer.mjs"));
	try {
		const result = await getMailer().sendMail({
			from: "QA Sender <sender@example.test>",
			to: ["one@example.test", "two@example.test"],
			cc: "copy@example.test",
			bcc: "blind@example.test",
			replyTo: "reply@example.test",
			subject: "Synthetic Compass Mailgun",
			text: "Synthetic text\nمرحبا",
			html: '<p>Synthetic <img src="cid:logo-1"></p>',
			attachments: [
				{
					filename: "report.bin",
					content: Buffer.from([0, 1, 2, 254, 255]),
					contentType: "application/octet-stream",
				},
				{
					filename: "logo.png",
					cid: "logo-1",
					content: Buffer.from([137, 80, 78, 71, 13, 10, 26, 10, 1]),
					contentType: "image/png",
				},
			],
		});
		process.stdout.write(JSON.stringify({ success: true, messageId: result.messageId }));
	} catch (error) {
		process.stdout.write(JSON.stringify({ success: false, status: Number(error.status) || null }));
	}
})().catch(() => {
	process.stderr.write("Synthetic client setup failed\n");
	process.exitCode = 1;
});
