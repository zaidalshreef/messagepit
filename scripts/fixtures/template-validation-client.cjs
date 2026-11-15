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
const client = (token, environment) =>
	new ServerClient(token || "synthetic-open-token", {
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
	const options = {
		Subject: template.Subject,
		TextBody: template.TextBody,
		HtmlBody: template.HtmlBody,
		TestRenderModel: { name: "<علي>" },
	};
	const result = await reader.validateTemplate(options);
	assert.equal(result.AllContentIsValid, true);
	assert.equal(result.Subject.RenderedContent, "Hello <علي>");
	assert.equal(result.TextBody.RenderedContent, "Team name_Value");
	assert.equal(result.HtmlBody.RenderedContent, "<p>&lt;علي&gt;</p>");
	assert.equal(result.SuggestedTemplateModel.team.name, "name_Value");
	assert.equal(result.SuggestedTemplateModelComplete, true);
	assert.deepEqual(result.Subject.ValidationErrors, []);
	const invalid = await reader.validateTemplate({ Subject: "Hello {{broken", TextBody: "Text {{name}}" });
	assert.equal(invalid.AllContentIsValid, false);
	assert.equal(invalid.Subject.ContentIsValid, false);
	assert.equal(invalid.Subject.ValidationErrors.length, 1);
	assert.equal(invalid.TextBody.RenderedContent, "Text name_Value");
	const loopModel = { company: { name: "Team" }, items: [{ name: "<one>" }, { name: "two" }] };
	const loop = await reader.validateTemplate({
		Subject: "Receipt {{#company}}{{name}}{{/company}}",
		TextBody: "{{#each items}}[{{@index}}={{this.name}}]{{else}}empty{{/each}}",
		HtmlBody: "{{#each items}}<p>{{this.name}}</p>{{else}}empty{{/each}}",
		TestRenderModel: loopModel,
	});
	assert.equal(loop.AllContentIsValid, true);
	assert.equal(loop.Subject.RenderedContent, "Receipt Team");
	assert.equal(loop.TextBody.RenderedContent, "[0=<one>][1=two]");
	assert.equal(loop.HtmlBody.RenderedContent, "<p>&lt;one&gt;</p><p>two</p>");
	assert.equal(loop.SuggestedTemplateModelComplete, false);
	assert.deepEqual(loop.SuggestedTemplateModel, loopModel);
	const invalidLayout = await reader.validateTemplate({ TextBody: "layout", TemplateType: "Layout" });
	assert.equal(invalidLayout.AllContentIsValid, false);
	assert.equal(invalidLayout.TextBody.ContentIsValid, false);
	assert.equal((await reader.validateTemplate(options)).AllContentIsValid, true);
	await assert.rejects(
		() => client(fixture.otherViewer, fixture.other).getTemplate("welcome"),
		(error) => error.statusCode === 404,
	);
	fs.writeFileSync("/exchange/done", "ok");
	console.log("Official SDK: scoped template validation and recovery passed");
}
main().catch((error) => {
	console.error("SDK validation fixture failed:", error.message);
	process.exitCode = 1;
});
