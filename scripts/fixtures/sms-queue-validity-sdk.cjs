// Run only through verify-sms-queue-validity-sdk.py's owned loopback gateway.
const assert = require("node:assert/strict");
const crypto = require("node:crypto");
const path = require("node:path");

const mode = process.env.DEVLAB_FIXTURE_MODE;
const origin = process.env.DEVLAB_FIXTURE_ORIGIN;
const fixtureToken = process.env.DEVLAB_FIXTURE_TOKEN;
const callback = process.env.DEVLAB_FIXTURE_CALLBACK;
const sdk = process.env.DEVLAB_FIXTURE_SDK;
const account = "AC00000000000000000000000000000001";
const standaloneSecret = "synthetic-queue-sdk-secret";
const adminPassword = "synthetic-queue-sdk-admin-password";
const sensitive = [standaloneSecret, adminPassword, fixtureToken];

assert.ok(["standalone", "local"].includes(mode), "Use the native fixture runner");
assert.ok(path.isAbsolute(sdk || ""), "Select the existing SDK package");
for (const value of [origin, callback]) {
	const url = new URL(value);
	assert.equal(url.protocol, "http:", "Fixture traffic must use local HTTP");
	assert.equal(url.hostname, "127.0.0.1", "Fixture traffic must use IPv4 loopback");
	assert.equal(url.username + url.password + url.hash, "", "Invalid fixture URL");
}
assert.match(fixtureToken || "", /^[0-9a-f]{48}$/, "Missing fixture gateway token");
assert.equal(require(path.join(sdk, "package.json")).version, "6.3.0", "Unexpected SDK version");
const twilio = require(sdk);
const RequestClient = require(path.join(sdk, "lib", "base", "RequestClient"));

function client(secret) {
	const transport = new RequestClient({ keepAlive: false, timeout: 8000 });
	return twilio(account, secret, {
		httpClient: {
			request(options) {
				const target = new URL(options.uri);
				assert.equal(target.origin, "https://api.twilio.com", "Unexpected SDK origin");
				assert.equal(target.username + target.password + target.hash, "", "Unexpected SDK URL");
				const collection = "/2010-04-01/Accounts/" + account + "/Messages.json";
				const message = new RegExp(
					"^/2010-04-01/Accounts/" + account + "/Messages/(SM|MM)[0-9a-f]{32}\\.json$",
				);
				const method = options.method.toLowerCase();
				assert.ok(
					(target.pathname === collection && ["get", "post"].includes(method)) ||
						(message.test(target.pathname) && method === "get"),
					"Unexpected SDK operation",
				);
				options.uri = origin + target.pathname + target.search;
				options.headers = { ...options.headers, "X-DevLab-Fixture": fixtureToken };
				options.allowRedirects = false;
				return transport.request(options);
			},
		},
	});
}

async function localRequest(method, target, payload, cookie, expected = 200) {
	assert.ok(target.startsWith("/") && !target.startsWith("//"), "Invalid fixture path");
	const headers = { Origin: origin, "X-DevLab-Fixture": fixtureToken };
	if (cookie) headers.Cookie = cookie;
	let body;
	if (payload instanceof URLSearchParams) {
		headers["Content-Type"] = "application/x-www-form-urlencoded";
		body = payload;
	} else if (payload !== undefined) {
		headers["Content-Type"] = "application/json";
		body = JSON.stringify(payload);
	}
	const response = await fetch(origin + target, { method, headers, body, redirect: "manual" });
	assert.equal(response.status, expected, "Fixture setup returned HTTP " + response.status);
	const text = await response.text();
	return {
		value: text && response.headers.get("content-type")?.includes("application/json") ? JSON.parse(text) : null,
		cookie: response.headers.get("set-cookie")?.split(";", 1)[0],
	};
}

const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
async function until(predicate, label, timeout = 20000) {
	const deadline = Date.now() + timeout;
	while (Date.now() < deadline) {
		const result = await predicate();
		if (result) return result;
		await sleep(200);
	}
	throw new Error("Timed out waiting for " + label);
}

async function configureLocal() {
	const login = await localRequest(
		"POST",
		"/auth/login",
		new URLSearchParams({ username: "admin", password: adminPassword, return_to: "/workspace" }),
		null,
		303,
	);
	assert.ok(login.cookie?.startsWith("messagepit_session="), "Local session was not issued");
	sensitive.push(login.cookie);
	const call = async (method, target, payload, expected = 200) =>
		(await localRequest(method, target, payload, login.cookie, expected)).value;
	const group = await call("POST", "/api/v1/groups", { name: "Synthetic SDK queue group" }, 201);
	const environments = [];
	for (const name of ["SDK queue", "SDK isolated"]) {
		const project = await call("POST", "/api/v1/groups/" + group.id + "/projects", { name }, 201);
		const environment = (await call("GET", "/api/v1/projects/" + project.id + "/environments")).environments[0];
		const writer = await call(
			"POST",
			"/api/v1/environments/" + environment.id + "/tokens",
			{ name: "Synthetic queue SDK writer", role: "developer", ttl_seconds: 3600 },
			201,
		);
		assert.ok(writer.secret, "Scoped credential was not issued");
		sensitive.push(writer.secret);
		environments.push({ id: environment.id, secret: writer.secret });
	}
	const selected = environments[0];
	const target = "/api/v1/environments/" + selected.id + "/sms-queue-settings";
	const previous = await call("GET", target);
	assert.ok(previous.revision, "Queue settings have no revision");
	const saved = await call("PUT", target, {
		revision: previous.revision,
		hold_seconds: 2,
		default_validity_seconds: 1,
	});
	assert.equal(saved.hold_seconds, 2, "Workspace queue hold was not saved");
	assert.equal(saved.default_validity_seconds, 1, "Workspace default validity was not saved");
	await localRequest("POST", "/__fixture/configure", { environment: selected.id, key: selected.secret }, null, 204);
	return { ...selected, foreign: environments[1], call };
}

async function main() {
	const challenge = crypto.randomBytes(16).toString("hex");
	const attestation = await localRequest("GET", "/__fixture/attest?challenge=" + challenge);
	const expectedProof = crypto
		.createHmac("sha256", fixtureToken)
		.update(challenge + "|" + callback + "|" + mode)
		.digest("hex");
	assert.equal(attestation.value?.proof, expectedProof, "The fixture gateway did not attest its run");
	let selected;
	if (mode === "local") selected = await configureLocal();
	else selected = { secret: standaloneSecret };
	const api = client(selected.secret);
	const base = { from: "+15550001111", to: "+15552223333", statusCallback: callback };
	if (selected.foreign) {
		await assert.rejects(
			client(selected.foreign.secret).messages.create({
				...base,
				body: "Synthetic foreign callback must be rejected",
				validityPeriod: 10,
			}),
			(error) => error.status === 403,
			"Another environment used the approved callback",
		);
	}
	const explicitExpired = await api.messages.create({
		...base,
		body: "Synthetic explicit expiry",
		validityPeriod: 1,
	});
	const successful = await api.messages.create({ ...base, body: "Synthetic queue handoff", validityPeriod: 10 });
	const defaultExpired = await api.messages.create({ ...base, body: "Synthetic default expiry" });
	for (const message of [explicitExpired, successful, defaultExpired]) {
		assert.match(message.sid, /^SM[0-9a-f]{32}$/, "Created SMS has an invalid ID");
		assert.equal(message.status, "queued", "Create did not report the initial queued state");
	}
	await assert.rejects(
		api.messages.create({ ...base, body: "Synthetic invalid validity", validityPeriod: 0 }),
		(error) => error.status === 400 && error.code === 21624,
		"Invalid validity was not rejected",
	);
	const expected = [
		{ sid: explicitExpired.sid, status: "failed", body: "Synthetic explicit expiry", code: 30036 },
		{ sid: successful.sid, status: "delivered", body: "Synthetic queue handoff", code: null },
		{ sid: defaultExpired.sid, status: "failed", body: "Synthetic default expiry", code: 30036 },
	];
	await until(async () => {
		for (const item of expected) {
			const message = await api.messages(item.sid).fetch();
			if (message.status !== item.status) return false;
			assert.equal(message.body, item.body, "Fetch returned the wrong capture");
			assert.equal(message.errorCode, item.code, "Fetch returned the wrong error code");
			if (item.status === "failed") assert.equal(message.dateSent, null, "Expired SMS reported a send time");
			else assert.ok(message.dateSent, "Successful handoff did not report a send time");
		}
		return true;
	}, "terminal SDK fetch states");
	const listed = await api.messages.list({ pageSize: 20, limit: 20 });
	assert.equal(listed.length, 3, "Rejected or foreign requests created a capture");
	for (const item of expected) {
		const message = listed.find((candidate) => candidate.sid === item.sid);
		assert.ok(message, "SDK list omitted a created capture");
		assert.equal(message.status, item.status, "List and fetch status disagree");
		assert.equal(message.errorCode, item.code, "List and fetch errors disagree");
	}
	const callbacks = await until(async () => {
		const events = (await localRequest("GET", "/__fixture/events")).value;
		if (!expected.every((item) => events.some((event) => event.sid === item.sid && event.status === item.status)))
			return false;
		return events;
	}, "signed terminal callbacks");
	for (const item of expected) {
		const events = callbacks.filter((event) => event.sid === item.sid);
		assert.ok(
			events.every((event) => event.signed),
			"A callback signature did not verify",
		);
		assert.deepEqual(
			events.map((event) => event.status),
			item.status === "failed" ? ["queued", "failed"] : ["queued", "sent", "delivered"],
			"Callback sequence does not match the queue outcome",
		);
		if (item.status === "failed")
			assert.equal(events.at(-1).error_code, "30036", "Expiry callback returned the wrong error code");
	}
	if (mode === "local") {
		for (const item of expected) {
			const report = await until(async () => {
				const value = await selected.call(
					"GET",
					"/api/v1/environments/" + selected.id + "/sms/" + item.sid + "/callback",
				);
				return value.state === "completed" ? value : null;
			}, "scoped callback report");
			assert.deepEqual(
				report.attempts.map((attempt) => attempt.status),
				item.status === "failed" ? ["queued", "failed"] : ["queued", "sent", "delivered"],
				"Scoped callback report disagrees with the receiver",
			);
			assert.ok(
				report.attempts.every((attempt) => attempt.outcome === "accepted"),
				"Callback report did not record acceptance",
			);
		}
	}
	console.log(
		JSON.stringify({
			result: "PASS",
			mode,
			checks: [
				"explicit expiry",
				"longer validity handoff",
				"local default expiry",
				"invalid period",
				"SDK fetch and list",
				"signed callbacks",
				...(mode === "local" ? ["scoped callback policy and reports"] : []),
			],
		}),
	);
}

main().catch((error) => {
	let message = String(error?.message || "SDK fixture failed");
	for (const value of sensitive) if (value) message = message.split(value).join("[redacted]");
	console.error(message.slice(0, 1500));
	process.exitCode = 1;
});
