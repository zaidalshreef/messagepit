// Run only through the disposable, owner-verified loopback fixture.
const assert = require("node:assert/strict");
const crypto = require("node:crypto");
const path = require("node:path");

const {
	DEVLAB_FIXTURE_ORIGIN: origin,
	DEVLAB_FIXTURE_TOKEN: fixtureToken,
	DEVLAB_FIXTURE_MODE: mode,
	DEVLAB_FIXTURE_SDK: sdkPrefix,
} = process.env;
const adminPassword = "synthetic-dynamic-reply-admin-password";
assert.ok(["open", "local"].includes(mode));
assert.ok(path.isAbsolute(sdkPrefix || ""));
assert.match(fixtureToken || "", /^[0-9a-f]{48}$/);
const endpoint = new URL(origin);
assert.equal(endpoint.protocol, "http:");
assert.equal(endpoint.hostname, "127.0.0.1");
assert.equal(endpoint.username + endpoint.password + endpoint.pathname.slice(1) + endpoint.search + endpoint.hash, "");

const modules = path.join(sdkPrefix, "node_modules", "@sendgrid");
const mail = require(path.join(modules, "mail"));
const { Client } = require(path.join(modules, "client"));
assert.equal(require(path.join(modules, "mail", "package.json")).version, "8.1.6");

async function request(method, target, payload, cookie, expected = 200) {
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
	assert.equal(response.status, expected, `Fixture API returned ${response.status}`);
	const text = await response.text();
	return {
		value: text && response.headers.get("content-type")?.includes("application/json") ? JSON.parse(text) : text,
		cookie: response.headers.get("set-cookie")?.split(";", 1)[0],
	};
}

function client(secret, environment) {
	const sender = new Client();
	sender.setApiKey(secret || "SG.synthetic-test-key");
	sender.setDefaultRequest("baseUrl", origin + "/");
	sender.setDefaultRequest("maxRedirects", 0);
	sender.setDefaultHeader("X-DevLab-Fixture", fixtureToken);
	sender.setDefaultHeader("X-DevLab-Environment", environment);
	const sendRequest = sender.request.bind(sender);
	sender.request = (options, ...args) => {
		const target = new URL(options.url, sender.defaultRequest.baseUrl);
		assert.equal(target.origin, origin, "Unexpected SDK origin");
		assert.equal(target.pathname, "/v3/mail/send", "Unexpected SDK route");
		assert.equal(target.search + target.hash + target.username + target.password, "");
		assert.equal(options.method, "POST", "Unexpected SDK method");
		return sendRequest({ ...options, maxRedirects: 0 }, ...args);
	};
	mail.setClient(sender);
	return mail;
}

async function rejectsStatus(fn, expected) {
	let result;
	try {
		await fn();
	} catch (error) {
		result = error.code;
	}
	assert.equal(result, expected, "Unexpected SDK rejection status");
}

async function main() {
	const challenge = crypto.randomBytes(16).toString("hex");
	const attested = await request("GET", "/__fixture/attest?challenge=" + challenge);
	const proof = crypto
		.createHmac("sha256", fixtureToken)
		.update(challenge + "|" + mode)
		.digest("hex");
	assert.equal(attested.value.proof, proof, "Fixture gateway did not attest its run");
	let cookie = "";
	if (mode === "local") {
		const login = await request(
			"POST",
			"/auth/login",
			new URLSearchParams({
				username: "admin",
				password: adminPassword,
				return_to: "/workspace",
			}),
			null,
			303,
		);
		cookie = login.cookie;
		assert.ok(cookie?.startsWith("messagepit_session="));
	}
	const api = async (method, target, payload, expected = 200) =>
		(await request(method, target, payload, cookie, expected)).value;
	const group = await api("POST", "/api/v1/groups", { name: "Synthetic reply SDK group" }, 201);
	const environments = [];
	for (const name of ["Allowed", "Other"]) {
		const project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name }, 201);
		const env = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0].id;
		let writer, viewer;
		if (mode === "local") {
			writer = await api(
				"POST",
				`/api/v1/environments/${env}/tokens`,
				{ name: "writer", role: "developer", ttl_seconds: 3600 },
				201,
			);
			viewer = await api(
				"POST",
				`/api/v1/environments/${env}/tokens`,
				{ name: "viewer", role: "viewer", ttl_seconds: 3600 },
				201,
			);
			assert.ok(writer.secret && viewer.secret);
		}
		environments.push({ id: env, writer: writer?.secret, viewer: viewer?.secret });
	}
	const [selected, other] = environments;
	const template = (
		await api(
			"POST",
			`/api/v1/environments/${selected.id}/email-templates`,
			{
				name: "Synthetic reply template",
				subject: "Hello {{name}}",
				text: "Body for {{name}}",
			},
			201,
		)
	).template;
	const personalizations = [
		{
			to: "one@example.test",
			dynamicTemplateData: { name: "Alice", reply: { email: "alice-reply@example.test", name: "Alice" } },
		},
		{
			to: "two@example.test",
			dynamicTemplateData: { name: "بدر", reply: { email: "badr-reply@example.test", name: "بدر" } },
		},
	];
	const base = { from: "sender@example.test", templateId: template.id, personalizations };
	const single = { ...base, replyTo: { email: "{{reply.email}}", name: "Team {{reply.name}}" } };
	const multiple = {
		...base,
		replyToList: [
			{ email: "{{reply.email}}", name: "Team {{reply.name}}" },
			{ email: "backup@example.test", name: "Backup" },
		],
	};
	for (const input of [single, multiple]) {
		const response = await client(selected.writer, selected.id).send(input);
		assert.equal(response[0].statusCode, 202, "SDK message was not accepted");
	}
	const list = await api("GET", `/api/v1/environments/${selected.id}/messages`);
	assert.equal(list.messages.length, 4, "Expected four captured messages");
	const seen = new Set();
	for (const item of list.messages) {
		const one = item.To?.[0]?.Address === "one@example.test";
		assert.ok(one || item.To?.[0]?.Address === "two@example.test");
		const expectedEmail = one ? "alice-reply@example.test" : "badr-reply@example.test";
		const expectedName = one ? "Team Alice" : "Team بدر";
		const detail = await api("GET", `/api/v1/environments/${selected.id}/messages/${item.ID}`);
		assert.equal(detail.ReplyTo[0].Address, expectedEmail);
		assert.equal(detail.ReplyTo[0].Name, expectedName);
		const raw = (
			await request("GET", `/api/v1/environments/${selected.id}/messages/${item.ID}/raw?dl=1`, undefined, cookie)
		).value;
		assert.match(raw, /(?:^|\r?\n)Reply-To:/i);
		assert.ok(raw.includes(expectedEmail), "Raw MIME lost its personalized reply address");
		if (detail.ReplyTo.length === 2) assert.equal(detail.ReplyTo[1].Address, "backup@example.test");
		else assert.equal(detail.ReplyTo.length, 1);
		seen.add(`${expectedEmail}:${detail.ReplyTo.length}`);
	}
	assert.equal(seen.size, 4, "Both SDK reply formats must be captured for each recipient");
	const badModel = [
		personalizations[0],
		{
			...personalizations[1],
			dynamicTemplateData: {
				name: "Badr",
				reply: { email: "badr-reply@example.test", name: "bad\r\nBcc: hidden@example.test" },
			},
		},
	];
	await rejectsStatus(
		() => client(selected.writer, selected.id).send({ ...single, personalizations: badModel }),
		400,
	);
	const invalidEmail = [
		{
			to: "invalid@example.test",
			dynamicTemplateData: { name: "Invalid", reply: { email: "invalid-email", name: "Invalid" } },
		},
	];
	await rejectsStatus(
		() => client(selected.writer, selected.id).send({ ...single, personalizations: invalidEmail }),
		400,
	);
	const duplicateModel = [
		{
			to: "duplicate@example.test",
			dynamicTemplateData: {
				name: "Duplicate",
				reply: { email: "same@example.test", other: "same@EXAMPLE.test", name: "Same" },
			},
		},
	];
	await rejectsStatus(
		() =>
			client(selected.writer, selected.id).send({
				...base,
				personalizations: duplicateModel,
				replyToList: [{ email: "{{reply.email}}" }, { email: "{{reply.other}}" }],
			}),
		400,
	);
	await rejectsStatus(() => client(other.writer, other.id).send(single), 400);
	if (mode === "local") await rejectsStatus(() => client(selected.viewer, selected.id).send(single), 401);
	assert.equal((await api("GET", `/api/v1/environments/${selected.id}/messages`)).messages.length, 4);
	assert.equal((await api("GET", `/api/v1/environments/${other.id}/messages`)).messages.length, 0);
	console.log(JSON.stringify({ result: "PASS", mode }));
}

main().catch((error) => {
	console.error("Dynamic-reply SDK fixture failed:", error.message);
	process.exitCode = 1;
});
