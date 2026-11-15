// Run only through verify-sms-media-delete-sdk.py's owned loopback gateway.
const assert = require("node:assert/strict");
const crypto = require("node:crypto");
const fs = require("node:fs");
const path = require("node:path");

const {
	DEVLAB_FIXTURE_ORIGIN: origin,
	DEVLAB_FIXTURE_TOKEN: token,
	DEVLAB_FIXTURE_CALLBACK: callback,
	DEVLAB_FIXTURE_SDK: sdk,
	DEVLAB_FIXTURE_PHASE: phase,
	DEVLAB_FIXTURE_STATE: statePath,
} = process.env;
const account = "AC00000000000000000000000000000001";
const secret = "synthetic-queue-sdk-secret";
assert.ok(["before-restart", "after-restart"].includes(phase));
assert.ok(path.isAbsolute(sdk || "") && path.isAbsolute(statePath || ""));
assert.match(token || "", /^[0-9a-f]{48}$/);
for (const value of [origin, callback]) {
	const address = new URL(value);
	assert.equal(address.protocol, "http:");
	assert.equal(address.hostname, "127.0.0.1");
	assert.equal(address.username + address.password + address.hash, "");
}
assert.equal(require(path.join(sdk, "package.json")).version, "6.3.0");
const twilio = require(sdk);
const RequestClient = require(path.join(sdk, "lib", "base", "RequestClient"));

function client(password) {
	const transport = new RequestClient({ keepAlive: false, timeout: 8000 });
	return twilio(account, password, {
		httpClient: {
			request(options) {
				const target = new URL(options.uri);
				assert.equal(target.origin, "https://api.twilio.com", "Unexpected SDK host");
				assert.equal(target.username + target.password + target.hash, "");
				const collection = `/2010-04-01/Accounts/${account}/Messages.json`;
				const item = new RegExp(
					`^/2010-04-01/Accounts/${account}/Messages/(SM|MM)[0-9a-f]{32}(?:\\.json|/Media(?:\\.json|/ME[0-9a-f]{32}\\.json))$`,
				);
				assert.ok(target.pathname === collection || item.test(target.pathname), "Unexpected SDK path");
				assert.ok(["get", "post", "delete"].includes(options.method.toLowerCase()));
				options.uri = origin + target.pathname + target.search;
				options.headers = { ...options.headers, "X-DevLab-Fixture": token };
				options.allowRedirects = false;
				return transport.request(options);
			},
		},
	});
}

async function attest() {
	const challenge = crypto.randomBytes(16).toString("hex");
	const response = await fetch(`${origin}/__fixture/attest?challenge=${challenge}`, {
		headers: { "X-DevLab-Fixture": token },
		redirect: "manual",
	});
	assert.equal(response.status, 200);
	const expected = crypto.createHmac("sha256", token).update(`${challenge}|${callback}|standalone`).digest("hex");
	assert.equal((await response.json()).proof, expected, "Gateway did not attest this fixture");
}

async function main() {
	await attest();
	const api = client(secret);
	if (phase === "before-restart") {
		const message = await api.messages.create({
			from: "+15550001111",
			to: "+15552223333",
			body: "x".repeat(300),
			mediaUrl: [
				"https://media.example.test/a?token=synthetic-a",
				"https://media.example.test/b",
				"https://media.example.test/a?token=synthetic-a",
			],
		});
		const media = await api.messages(message.sid).media.list({ pageSize: 1, limit: 10 });
		assert.equal(media.length, 3);
		const ids = media.map((item) => item.sid);
		assert.equal(new Set(ids).size, 3, "Duplicate references must have distinct IDs");
		const originalSegments = (await api.messages(message.sid).fetch()).numSegments;
		assert.equal(originalSegments, "1", "MMS estimate was unexpected");
		assert.equal(await api.messages(message.sid).media(ids[1]).remove(), true);
		assert.deepEqual(
			(await api.messages(message.sid).media.list({ pageSize: 1, limit: 10 })).map((item) => item.sid),
			[ids[0], ids[2]],
		);
		await assert.rejects(api.messages(message.sid).media(ids[1]).fetch(), (error) => error.status === 404);
		await assert.rejects(api.messages(message.sid).media(ids[1]).remove(), (error) => error.status === 404);
		await assert.rejects(
			client("synthetic-wrong").messages(message.sid).media(ids[0]).remove(),
			(error) => error.status === 403,
		);
		const updated = await api.messages(message.sid).fetch();
		assert.equal(updated.numMedia, "2");
		assert.equal(updated.numSegments, originalSegments);
		fs.writeFileSync(statePath, JSON.stringify({ sid: message.sid, ids, originalSegments }), { mode: 0o600 });
	} else {
		const { sid, ids, originalSegments } = JSON.parse(fs.readFileSync(statePath, "utf8"));
		assert.deepEqual(
			(await api.messages(sid).media.list({ pageSize: 1, limit: 10 })).map((item) => item.sid),
			[ids[0], ids[2]],
		);
		await assert.rejects(api.messages(sid).media(ids[1]).fetch(), (error) => error.status === 404);
		assert.equal((await api.messages(sid).fetch()).numMedia, "2");
		assert.equal(await api.messages(sid).media(ids[0]).remove(), true);
		assert.equal(await api.messages(sid).media(ids[2]).remove(), true);
		assert.deepEqual(await api.messages(sid).media.list({ pageSize: 1, limit: 10 }), []);
		const remaining = await api.messages(sid).fetch();
		assert.equal(remaining.numMedia, "0");
		assert.equal(remaining.numSegments, originalSegments, "Deleting media changed the captured segment estimate");
	}
	console.log(JSON.stringify({ result: "PASS", phase }));
}

main().catch((error) => {
	console.error(error.message);
	process.exitCode = 1;
});
