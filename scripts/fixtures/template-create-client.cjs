// Uses only an isolated loopback fixture and the locally installed official SDK.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const { ServerClient } = require("/sdk/node_modules/postmark");
assert.equal(require("/sdk/node_modules/postmark/package.json").version, "5.1.1");
const fixture = JSON.parse(fs.readFileSync("/exchange/fixture.json", "utf8"));
const origin = new URL(fixture.endpoint);
assert.equal(origin.protocol, "http:");
assert.equal(origin.hostname, "127.0.0.1");
assert.equal(origin.pathname, "/");
assert.equal(origin.username + origin.password + origin.search + origin.hash, "");
const client = (token, environment) => new ServerClient(token || "synthetic-open-token", {
	requestHost: origin.host,
	useHttps: false,
	fetch: (url, options) => {
		const target = new URL(url);
		assert.equal(target.origin, origin.origin);
		assert.ok(target.pathname === "/templates" || target.pathname.startsWith("/templates/") || target.pathname === "/email/withTemplate");
		return fetch(url, { ...options, headers: { ...options.headers, "X-DevLab-Environment": environment } });
	},
});
let stage = "setup";
async function main() {
	const writer = client(fixture.writer, fixture.environment);
	const payload = { Name: "SDK welcome", Alias: "sdk-welcome", Subject: "Hello {{name}}", TextBody: "Body {{name}}", TemplateType: "Standard" };
	stage = "create";
	const created = await writer.createTemplate(payload);
	assert.ok(created.TemplateId > 0);
	assert.equal(created.Name, payload.Name);
	assert.equal(created.Alias, payload.Alias);
	assert.equal(created.Active, true);
	stage = "read";
	assert.equal((await writer.getTemplate(created.TemplateId)).Subject, payload.Subject);
	await assert.rejects(() => writer.createTemplate(payload), (error) => error.statusCode === 422);
	await assert.rejects(() => writer.createTemplate({ ...payload, Alias: "layout", TemplateType: "Layout" }), (error) => error.statusCode === 422);
	if (fixture.mode === "local") {
		await assert.rejects(() => client(fixture.viewer, fixture.environment).createTemplate({ ...payload, Alias: "viewer" }), (error) => error.statusCode === 401);
	}
	await assert.rejects(() => client(fixture.otherWriter, fixture.other).getTemplate(payload.Alias), (error) => error.statusCode === 404);
	stage = "recovery";
	const recovery = await writer.createTemplate({ Name: "No alias", Subject: "Ready", TextBody: "Local" });
	assert.ok(recovery.TemplateId > 0 && recovery.TemplateId !== created.TemplateId);
	assert.equal(recovery.Alias, null);
	stage = "send";
	const sent = await writer.sendEmailWithTemplate({ From: "sender@example.test", To: "recipient@example.test", TemplateId: created.TemplateId, TemplateModel: { name: "SDK" } });
	assert.equal(sent.ErrorCode, 0);
	fs.writeFileSync("/exchange/done", "ok");
	console.log("Official SDK: create, scoped read, send, failure and recovery passed");
}
main().catch((error) => {
	console.error("SDK create fixture failed at " + stage + ":", error.message);
	process.exitCode = 1;
});
