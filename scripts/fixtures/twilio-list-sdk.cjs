// Run only inside the isolated disposable workspace created by the verifier.
const assert = require("node:assert/strict");
const path = require("node:path");

if (process.env.DEVLAB_SMS_LIST_FIXTURE !== "1") throw new Error("Use the disposable list verifier.");
const sdk = path.join("/sdk", "node_modules", "twilio");
assert.equal(require(path.join(sdk, "package.json")).version, "6.3.0", "Unexpected SDK version");
const twilio = require(sdk);
const RequestClient = require(path.join(sdk, "lib", "base", "RequestClient"));
const account = "AC00000000000000000000000000000001";
const secret = "synthetic-sms-list-secret";
const sender = "+15550001111";
const recipient = "+15552223333";
const captureOrigin = "http://127.0.0.1:8200";

function client(accountSID, password, resourceAccountSID = accountSID, injectedQuery = null) {
	const transport = new RequestClient({ keepAlive: false });
	return twilio(accountSID, password, {
		accountSid: resourceAccountSID,
		httpClient: {
			request(options) {
				const target = new URL(options.uri);
				const collection = `/2010-04-01/Accounts/${resourceAccountSID}/Messages.json`;
				const messagePath = new RegExp(
					`^/2010-04-01/Accounts/${resourceAccountSID}/Messages/(SM|MM)[0-9a-f]{32}(?:\\.json|/Media(?:\\.json|/ME[0-9a-f]{32}\\.json))$`,
				);
				assert.equal(target.origin, "https://api.twilio.com", "Unexpected SDK host");
				assert.ok(
					target.pathname === collection || messagePath.test(target.pathname),
					"Unexpected SDK operation",
				);
				assert.ok(["get", "post", "delete"].includes(options.method.toLowerCase()), "Unexpected SDK method");
				if (injectedQuery && options.method.toLowerCase() === "post") {
					target.searchParams.append(injectedQuery.field, injectedQuery.value);
				}
				options.uri = captureOrigin + target.pathname + target.search;
				return transport.request(options);
			},
		},
	});
}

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
	const api = client(account, secret);
	const mismatched = client("AC00000000000000000000000000000002", secret, account);
	await assert.rejects(
		mismatched.messages.create({ from: sender, to: recipient, body: "Synthetic account mismatch" }),
		(error) => error.status === 403,
		"SDK must reject a username that differs from the request account",
	);
	const duplicate = client(account, secret, account, { field: "To", value: "+15554445555" });
	await assert.rejects(
		duplicate.messages.create({ from: sender, to: recipient, body: "Synthetic duplicate" }),
		(error) => error.status === 400,
		"A query value conflicting with the SDK form must be rejected",
	);
	const expected = new Set();
	for (let i = 0; i < 5; i++) {
		const message = await api.messages.create({ from: sender, to: recipient, body: `Synthetic list ${i}` });
		expected.add(message.sid);
	}
	const otherRecipient = await api.messages.create({
		from: sender,
		to: "+15553334444",
		body: "Synthetic other recipient",
	});
	const found = await api.messages.list({ pageSize: 2, limit: 10, from: sender, to: recipient });
	assert.equal(found.length, 5, "SDK did not traverse every matching page");
	assert.deepEqual(new Set(found.map((message) => message.sid)), expected, "SDK returned incorrect captures");
	assert.ok(
		found.every((message) => message.body.startsWith("Synthetic list ")),
		"SDK lost a message body",
	);
	const first = await api.messages.page({ pageSize: 2 });
	assert.equal(first.instances.length, 2, "SDK first page has the wrong size");
	const second = await first.nextPage();
	assert.equal(second.instances.length, 2, "SDK next page failed");
	const all = await api.messages.list({ pageSize: 2, limit: 10 });
	assert.equal(all.length, 6, "SDK unfiltered list missed a capture");
	assert.ok(
		all.some((message) => message.sid === otherRecipient.sid),
		"SDK omitted the other recipient",
	);
	const otherAccount = client("AC00000000000000000000000000000002", secret);
	assert.equal((await otherAccount.messages.list({ limit: 10 })).length, 0, "SDK crossed accounts");
	const day = found[0].dateSent.toISOString().slice(0, 10);
	const expectedDay = new Set(
		found.filter((message) => message.dateSent.toISOString().slice(0, 10) === day).map((message) => message.sid),
	);
	const options = { pageSize: 2, limit: 10, from: sender, to: recipient };
	const onDay = await api.messages.list({ ...options, dateSent: new Date(`${day}T00:00:00Z`) });
	assert.deepEqual(
		new Set(onDay.map((message) => message.sid)),
		expectedDay,
		"SDK exact date filter missed captures",
	);
	const inRange = await api.messages.list({
		...options,
		dateSentAfter: new Date(`${day}T00:00:00Z`),
		dateSentBefore: new Date(`${day}T00:00:00Z`),
	});
	assert.deepEqual(new Set(inRange.map((message) => message.sid)), expectedDay, "SDK date range missed captures");
	await assert.rejects(api.messages.list({ dateSent: "invalid-date" }), (error) => error.status === 400);
	await assert.rejects(client(account, "wrong").messages.list({ limit: 10 }), (error) => error.status === 403);
	const urls = ["https://media.example.test/one?token=synthetic-one", "https://media.example.test/two"];
	const mediaMessage = await api.messages.create({
		from: sender,
		to: recipient,
		body: "Synthetic media",
		mediaUrl: urls,
	});
	const page = await api.messages(mediaMessage.sid).media.page({ pageSize: 1 });
	assert.equal(page.instances.length, 1, "First media page was not bounded");
	const next = await page.nextPage();
	assert.equal(next.instances.length, 1, "Next media page was not returned");
	const previous = await next.previousPage();
	assert.equal(previous.instances[0].sid, page.instances[0].sid, "Previous media page changed its reference");
	const items = await api.messages(mediaMessage.sid).media.list({ pageSize: 1, limit: 10 });
	assert.equal(items.length, 2, "SDK did not traverse media pages");
	assert.notEqual(items[0].sid, items[1].sid, "Distinct references share an identifier");
	for (const item of items) {
		assert.match(item.sid, /^ME[0-9a-f]{32}$/);
		assert.equal(item.parentSid, mediaMessage.sid);
		assert.equal(item.accountSid, account);
		assert.equal(item.contentType, null, "Unknown content type should be null");
		const detail = await api.messages(mediaMessage.sid).media(item.sid).fetch();
		assert.equal(detail.sid, item.sid, "Media ID changed between list and fetch");
	}
	const authorization = "Basic " + Buffer.from(account + ":" + secret).toString("base64");
	const detail = await fetch(captureOrigin + items[0].uri, { headers: { authorization } });
	assert.equal(detail.status, 200);
	assert.equal(detail.headers.get("cache-control"), "no-store");
	assert.equal(detail.headers.get("x-mim-devlab-simulation"), "true");
	assert.equal((await detail.json()).source_url, urls[0], "Raw metadata lost the source reference");
	const content = await fetch(captureOrigin + items[0].uri.slice(0, -5), {
		headers: { authorization },
		redirect: "manual",
	});
	assert.equal(content.status, 501, "Unavailable content should be explicit");
	assert.equal(content.headers.get("location"), null, "Unavailable content must not redirect");
	await assert.rejects(otherAccount.messages(mediaMessage.sid).media.list(), (error) => error.status === 404);
	await api.messages(mediaMessage.sid).remove();
	await assert.rejects(api.messages(mediaMessage.sid).media.list(), (error) => error.status === 404);
	console.log("PASS: SDK SMS list, account boundaries and local media metadata");
}

main().catch((error) => {
	console.error(error.message);
	process.exitCode = 1;
});
