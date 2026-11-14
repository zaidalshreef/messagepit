// Run only against a disposable, network-isolated local workspace.
const assert = require("node:assert/strict");
const { ServerClient } = require("/sdk/node_modules/postmark");
const { version } = require("/sdk/node_modules/postmark/package.json");
const origin = "http://127.0.0.1:8100";

async function main() {
	for (let attempt = 0; ; attempt++) {
		try {
			if ((await fetch("http://127.0.0.1:8025/readyz")).ok) break;
		} catch {
			// The local application is starting.
		}
		if (attempt >= 90) throw new Error("Local application did not become ready");
		await new Promise((resolve) => setTimeout(resolve, 500));
	}
	const client = new ServerClient("synthetic", {
		requestHost: "127.0.0.1:8100",
		useHttps: false,
		fetch: (url, options) => {
			assert.equal(new URL(url).origin, origin, "Client attempted a non-local host");
			return fetch(url, options);
		},
	});
	const message = {
		From: "sender@example.test",
		To: "receiver@example.test",
		Subject: "Synthetic tracking settings",
		TextBody: "https://example.test/path",
		HtmlBody: '<a href="https://example.test/path">Link</a>',
		TrackOpens: true,
		TrackLinks: "HtmlAndText",
	};
	const sent = await client.sendEmail(message);
	assert.equal(sent.ErrorCode, 0);
	const detail = await client.getOutboundMessageDetails(sent.MessageID);
	assert.equal(detail.TrackOpens, true);
	assert.equal(detail.TrackLinks, "HtmlAndText");
	assert.equal(detail.Sandboxed, true);
	assert.equal(detail.TextBody.trim(), message.TextBody);
	assert.equal(detail.HtmlBody.trim(), message.HtmlBody);
	const batch = await client.sendEmailBatch([
		{ ...message, TrackOpens: false, TrackLinks: "None" },
		{ ...message, TrackLinks: "invalid" },
	]);
	assert.deepEqual(
		batch.map((item) => item.ErrorCode),
		[0, 300],
	);
	const batchDetail = await client.getOutboundMessageDetails(batch[0].MessageID);
	assert.equal(batchDetail.TrackOpens, false);
	assert.equal(batchDetail.TrackLinks, "None");
	process.stdout.write(`PASS: requested tracking settings; local Node SDK ${version}\n`);
}

main().catch((error) => {
	process.stderr.write(`FAIL: ${error.message}\n`);
	process.exitCode = 1;
});
