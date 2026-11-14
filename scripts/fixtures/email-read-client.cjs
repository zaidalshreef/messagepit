// Run only in a disposable, network-isolated workspace.
const assert = require("node:assert/strict");
if (process.env.DEVLAB_EMAIL_READ_FIXTURE !== "1") throw new Error("Use an isolated workspace.");
const { ServerClient } = require("/sdk/node_modules/postmark");
assert.equal(require("/sdk/node_modules/postmark/package.json").version, "5.1.1");
const origin = "http://127.0.0.1:8100";
const client = new ServerClient("synthetic-email-key", {
	requestHost: "127.0.0.1:8100",
	useHttps: false,
	fetch: (url, options) => {
		const target = new URL(url);
		assert.equal(target.origin, origin, "Unexpected SDK host");
		assert.ok(
			target.pathname === "/email" ||
				target.pathname === "/messages/outbound" ||
				/^\/messages\/outbound\/[0-9a-f-]+\/(details|dump)$/.test(target.pathname),
		);
		return fetch(url, options);
	},
});

async function main() {
	for (let attempt = 0; ; attempt++) {
		try {
			if ((await fetch("http://127.0.0.1:8025/readyz")).ok) break;
		} catch {}
		if (attempt >= 120) throw new Error("Disposable workspace did not become ready");
		await new Promise((resolve) => setTimeout(resolve, 250));
	}
	const sent = await client.sendEmail({
		From: "sender@example.test",
		To: "recipient@example.test",
		Bcc: "blind@example.test",
		Subject: "Synthetic read",
		TextBody: "مرحبا developer",
		Tag: "fixture-tag",
		Metadata: { scenario: "search" },
	});
	const search = await client.getOutboundMessages({
		count: 10,
		offset: 0,
		recipient: "recipient@example.test",
		tag: "fixture-tag",
	});
	assert.equal(search.TotalCount, 1);
	assert.equal(search.Messages[0].MessageID, sent.MessageID);
	assert.equal(search.Messages[0].Metadata.scenario, "search");
	assert.equal(search.Messages[0].Sandboxed, true);
	const detail = await client.getOutboundMessageDetails(sent.MessageID);
	const dump = await client.getOutboundMessageDump(sent.MessageID);
	assert.equal(detail.MessageID, sent.MessageID);
	assert.equal(detail.TextBody, "مرحبا developer");
	assert.equal(detail.Bcc[0].Email, "blind@example.test");
	assert.equal(detail.Sandboxed, true);
	assert.equal(typeof detail.ReceivedAt, "string");
	assert.equal(search.Messages[0].ReceivedAt, detail.ReceivedAt);
	const exactTime = await client.getOutboundMessages({
		count: 10,
		offset: 0,
		fromDate: detail.ReceivedAt,
		toDate: detail.ReceivedAt,
	});
	assert.equal(exactTime.TotalCount, 1);
	assert.equal(exactTime.Messages[0].MessageID, sent.MessageID);
	assert.equal(dump.Body, detail.Body);
	assert.ok(!dump.Body.includes("blind@example.test"));
	await assert.rejects(
		client.getOutboundMessageDetails("00000000-0000-4000-8000-000000000000"),
		(error) => error.statusCode === 404,
	);
	console.log("PASS: local SDK send, exact receipt-time search, details, raw dump and missing ID");
}

main().catch((error) => {
	console.error(error.message);
	process.exitCode = 1;
});
