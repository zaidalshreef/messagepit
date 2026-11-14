// Synthetic browser-test bridge. It exposes only the local template SDK methods.
const assert = require("node:assert/strict");
const http = require("node:http");
const path = require("node:path");

const sdk = process.env.DEVLAB_POSTMARK_SDK_DIR;
if (!sdk || !path.isAbsolute(sdk)) throw new Error("Set DEVLAB_POSTMARK_SDK_DIR to the installed SDK directory.");
assert.equal(require(path.join(sdk, "node_modules/postmark/package.json")).version, "5.1.1");
const { ServerClient } = require(path.join(sdk, "node_modules/postmark"));
const targetOrigin = "http://127.0.0.1:8181";
const actions = new Set(["create", "edit", "delete", "get", "list"]);

function client(token, environment) {
	return new ServerClient(token, {
		requestHost: "127.0.0.1:8181",
		useHttps: false,
		fetch: (url, options) => {
			const target = new URL(url);
			assert.equal(target.origin, targetOrigin, "SDK attempted a nonlocal origin.");
			assert.ok(
				target.pathname === "/templates" ||
					target.pathname === "/templates/" ||
					/^\/templates\/[A-Za-z0-9._-]+$/.test(target.pathname),
			);
			assert.ok(["GET", "POST", "PUT", "DELETE"].includes(options.method));
			return fetch(url, { ...options, headers: { ...options.headers, "X-DevLab-Environment": environment } });
		},
	});
}

const server = http.createServer(async (request, response) => {
	const reply = (code, payload) => {
		response.writeHead(code, { "Content-Type": "application/json", "Cache-Control": "no-store" });
		response.end(JSON.stringify(payload));
	};
	if (request.method !== "POST" || request.url !== "/sdk") return reply(404, { ok: false });
	let body = "";
	for await (const chunk of request) {
		body += chunk;
		if (body.length > 65536) return reply(413, { ok: false });
	}
	let input;
	try {
		input = JSON.parse(body);
	} catch {
		return reply(400, { ok: false });
	}
	if (
		!input ||
		!actions.has(input.action) ||
		typeof input.token !== "string" ||
		typeof input.environment !== "string"
	) {
		return reply(400, { ok: false });
	}
	if (
		["edit", "delete", "get"].includes(input.action) &&
		!/^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$/.test(String(input.id))
	) {
		return reply(400, { ok: false });
	}
	try {
		const sdkClient = client(input.token, input.environment);
		let result;
		if (input.action === "create") result = await sdkClient.createTemplate(input.payload);
		else if (input.action === "edit") result = await sdkClient.editTemplate(input.id, input.payload);
		else if (input.action === "delete") result = await sdkClient.deleteTemplate(input.id);
		else if (input.action === "get") result = await sdkClient.getTemplate(input.id);
		else result = await sdkClient.getTemplates();
		return reply(200, { ok: true, result });
	} catch (error) {
		return reply(200, {
			ok: false,
			status: Number(error.statusCode || error.status || 0),
			code: Number(error.code || 0),
		});
	}
});
server.listen(8183, "127.0.0.1", () => process.stdout.write("Synthetic pinned SDK bridge ready on loopback.\n"));
process.on("SIGTERM", () => server.close());
