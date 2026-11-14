// Runs only against an isolated loopback fixture and the installed official SDK.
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
		assert.ok(["/templates/welcome", "/templates/validate"].includes(target.pathname));
		return fetch(url, { ...options, headers: { ...options.headers, "X-DevLab-Environment": environment } });
	},
});
async function main() {
	const reader = client(fixture.viewer, fixture.environment);
	const template = await reader.getTemplate("welcome");
	const options = { Subject: template.Subject, TextBody: template.TextBody, HtmlBody: template.HtmlBody, TestRenderModel: { name: "<علي>" } };
	const result = await reader.validateTemplate(options);
	assert.equal(result.AllContentIsValid, true);
	assert.equal(result.Subject.RenderedContent, "Hello <علي>");
	assert.equal(result.TextBody.RenderedContent, "Team name_Value");
	assert.equal(result.HtmlBody.RenderedContent, "<p>&lt;علي&gt;</p>");
	assert.equal(result.SuggestedTemplateModel.team.name, "name_Value");
	assert.deepEqual(result.Subject.ValidationErrors, []);
	const invalid = await reader.validateTemplate({ Subject: "Hello {{broken", TextBody: "Text {{name}}" });
	assert.equal(invalid.AllContentIsValid, false);
	assert.equal(invalid.Subject.ContentIsValid, false);
	assert.equal(invalid.Subject.ValidationErrors.length, 1);
	assert.equal(invalid.TextBody.RenderedContent, "Text name_Value");
	await assert.rejects(() => reader.validateTemplate({ TextBody: "{{#each x}}{{this}}{{/each}}" }), (error) => error.statusCode === 422);
	assert.equal((await reader.validateTemplate(options)).AllContentIsValid, true);
	await assert.rejects(() => client(fixture.otherViewer, fixture.other).getTemplate("welcome"), (error) => error.statusCode === 404);
	fs.writeFileSync("/exchange/done", "ok");
	console.log("Official SDK: scoped template validation and recovery passed");
}
main().catch((error) => {
	console.error("SDK validation fixture failed:", error.message);
	process.exitCode = 1;
});
