// Run only inside the disposable, network-isolated verifier.
const assert = require("node:assert/strict");
const path = require("node:path");

if (process.env.DEVLAB_SMS_BODY_LIMIT_FIXTURE !== "1") throw new Error("Use the isolated body-limit verifier.");
const sdk = path.join("/sdk", "node_modules", "twilio");
assert.equal(require(path.join(sdk, "package.json")).version, "6.3.0");
const twilio = require(sdk);
const RequestClient = require(path.join(sdk, "lib", "base", "RequestClient"));
const account = "AC00000000000000000000000000000001";
const secret = "synthetic-sms-body-limit-secret";
const transport = new RequestClient({ keepAlive: false });
const api = twilio(account, secret, {
	httpClient: {
		request(options) {
			const target = new URL(options.uri);
			assert.equal(target.origin, "https://api.twilio.com");
			assert.match(
				target.pathname,
				new RegExp(`^/2010-04-01/Accounts/${account}/Messages(?:\\.json|/(?:SM|MM)[0-9a-f]{32}\\.json)$`),
			);
			assert.ok(["get", "post"].includes(options.method.toLowerCase()));
			options.uri = "http://127.0.0.1:8200" + target.pathname + target.search;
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

async function main() {
	await ready();
	const input = { from: "+15550001111", to: "+15552223333" };
	const expected = new Set();
	const assertUnpriced = (message) => {
		assert.equal(message.price, null);
		assert.equal(message.priceUnit, null);
	};
	for (const body of ["a".repeat(1600), "🙂".repeat(1600)]) {
		const message = await api.messages.create({ ...input, body });
		assert.equal(message.body, body);
		assertUnpriced(message);
		const fetched = await api.messages(message.sid).fetch();
		assert.equal(fetched.body, body);
		assertUnpriced(fetched);
		expected.add(message.sid);
	}
	for (const body of ["a".repeat(1601), "م".repeat(1601), "🙂".repeat(1601)]) {
		await assert.rejects(
			api.messages.create({ ...input, body }),
			(error) => error.status === 400 && error.code === 21617,
		);
	}
	const unicodeBody = "“" + "a".repeat(100) + "”";
	const unencoded = await api.messages.create({ ...input, body: unicodeBody, smartEncoded: false });
	assert.equal(unencoded.body, unicodeBody);
	assert.equal(unencoded.numSegments, "2");
	assert.equal((await api.messages(unencoded.sid).fetch()).body, unicodeBody);
	expected.add(unencoded.sid);
	const encoded = await api.messages.create({ ...input, body: unicodeBody, smartEncoded: true });
	assert.equal(encoded.body, '"' + "a".repeat(100) + '"');
	assert.equal(encoded.numSegments, "1");
	assert.equal((await api.messages(encoded.sid).fetch()).body, encoded.body);
	expected.add(encoded.sid);
	await assert.rejects(
		api.messages.create({
			...input,
			body: unicodeBody,
			smartEncoded: true,
			mediaUrl: ["https://example.test/image"],
		}),
		(error) => error.status === 400 && error.message.includes("SmartEncoded=true is not supported for MMS"),
	);
	const ordinarySMS = await api.messages.create({ ...input, body: "x".repeat(161), sendAsMms: false });
	assert.equal(ordinarySMS.numSegments, "2");
	expected.add(ordinarySMS.sid);
	const forced = await api.messages.create({ ...input, body: "x".repeat(161), sendAsMms: true });
	assert.match(forced.sid, /^MM[0-9a-f]{32}$/);
	assert.equal(forced.numSegments, "1");
	assert.equal(forced.numMedia, "0");
	const fetchedForced = await api.messages(forced.sid).fetch();
	assert.equal(fetchedForced.body, forced.body);
	assert.equal(fetchedForced.numSegments, "1");
	assert.equal(fetchedForced.numMedia, "0");
	expected.add(forced.sid);
	const forcedMedia = await api.messages.create({
		...input,
		body: "Synthetic forced MMS with media",
		sendAsMms: true,
		mediaUrl: ["https://example.test/image"],
	});
	assert.match(forcedMedia.sid, /^MM[0-9a-f]{32}$/);
	assert.equal(forcedMedia.numMedia, "1");
	assert.equal(forcedMedia.numSegments, "1");
	const fetchedForcedMedia = await api.messages(forcedMedia.sid).fetch();
	assert.equal(fetchedForcedMedia.body, forcedMedia.body);
	assert.equal(fetchedForcedMedia.numMedia, "1");
	assert.equal(fetchedForcedMedia.numSegments, "1");
	expected.add(forcedMedia.sid);
	await assert.rejects(
		api.messages.create({ ...input, body: unicodeBody, smartEncoded: true, sendAsMms: true }),
		(error) => error.status === 400 && error.message.includes("SmartEncoded=true is not supported for MMS"),
	);
	const messagingServiceSid = "MG0123456789abcdef0123456789abcdef";
	const scheduled = await api.messages.create({
		...input,
		body: "Synthetic “scheduled” message",
		smartEncoded: true,
		messagingServiceSid,
		scheduleType: "fixed",
		sendAt: new Date(Date.now() + 60 * 60 * 1000),
	});
	assert.equal(scheduled.status, "scheduled");
	assert.equal(scheduled.body, 'Synthetic "scheduled" message');
	assert.equal(scheduled.dateSent, null);
	assert.equal((await api.messages(scheduled.sid).fetch()).status, "scheduled");
	const canceled = await api.messages(scheduled.sid).update({ status: "canceled" });
	assert.equal(canceled.status, "canceled");
	assert.equal(canceled.dateSent, null);
	await assert.rejects(
		api.messages(scheduled.sid).update({ status: "canceled" }),
		(error) => error.status === 400 && error.code === 30409,
	);
	expected.add(scheduled.sid);
	const senderless = await api.messages.create({ to: input.to, body: "x".repeat(161), messagingServiceSid });
	assert.equal(senderless.status, "accepted");
	assert.equal(senderless.numSegments, "0");
	const senderlessAfter = await api.messages(senderless.sid).fetch();
	assert.equal(senderlessAfter.status, "delivered");
	assert.equal(senderlessAfter.numSegments, "2");
	assert.equal(senderless.from, null);
	assert.equal(senderlessAfter.from, null);
	expected.add(senderless.sid);
	const explicit = await api.messages.create({ ...input, body: "x".repeat(161), messagingServiceSid });
	assert.equal(explicit.numSegments, "2");
	assert.equal(explicit.from, input.from);
	assert.equal((await api.messages(explicit.sid).fetch()).from, input.from);
	expected.add(explicit.sid);
	const captures = await api.messages.list({ limit: 10 });
	assert.equal(expected.size, 10);
	assert.deepEqual(new Set(captures.map((message) => message.sid)), expected);
	for (const message of captures) assertUnpriced(message);
	assert.equal(captures.find((message) => message.sid === forced.sid).numSegments, "1");
	assert.equal(captures.find((message) => message.sid === forcedMedia.sid).numMedia, "1");
	assert.equal(captures.find((message) => message.sid === senderless.sid).from, null);
	assert.equal(captures.find((message) => message.sid === explicit.sid).from, input.from);
	assert.equal((await api.messages(senderless.sid).update({ body: "" })).from, null);
	assert.equal((await api.messages(explicit.sid).update({ body: "" })).from, input.from);
	const updated = await api.messages([...expected][0]).update({ body: "" });
	assertUnpriced(updated);
	assert.equal(updated.body, "");
	console.log("PASS: SDK body limits, smart encoding, forced MMS, scheduling and response fields");
}

main().catch((error) => {
	console.error(error.message);
	process.exitCode = 1;
});
