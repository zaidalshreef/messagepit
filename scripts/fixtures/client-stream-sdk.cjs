// Verify the pinned SDK's local request shapes without contacting a service.
const assert = require("node:assert/strict");
const path = require("node:path");

const sdkDir = process.env.DEVLAB_POSTMARK_SDK_DIR;
if (!sdkDir || !path.isAbsolute(sdkDir)) throw new Error("Set DEVLAB_POSTMARK_SDK_DIR to the installed SDK directory.");
assert.equal(require(path.join(sdkDir, "node_modules/postmark/package.json")).version, "5.1.1");
const { ServerClient } = require(path.join(sdkDir, "node_modules/postmark"));
const requests = [];
const client = new ServerClient("synthetic-token", {
	requestHost: "127.0.0.1:1",
	useHttps: false,
	fetch: async (url, options) => {
		const target = new URL(url);
		assert.equal(target.origin, "http://127.0.0.1:1");
		requests.push({
			method: options.method,
			path: target.pathname,
			query: target.searchParams,
			body: options.body,
		});
		return new Response(JSON.stringify({ ID: "alerts", ServerID: 123, MessageStreams: [], TotalCount: 0 }), {
			status: 200,
			headers: { "Content-Type": "application/json" },
		});
	},
});

(async () => {
	await client.getMessageStreams({ MessageStreamType: "Transactional", IncludeArchivedStreams: true });
	await client.getMessageStream("alerts");
	await client.createMessageStream({ ID: "alerts", Name: "Alerts", MessageStreamType: "Transactional" });
	await client.editMessageStream("alerts", { Name: "Updated" });
	await client.archiveMessageStream("alerts");
	await client.unarchiveMessageStream("alerts");
	assert.deepEqual(
		requests.map(({ method, path }) => [method, path]),
		[
			["GET", "/message-streams"],
			["GET", "/message-streams/alerts"],
			["POST", "/message-streams"],
			["PATCH", "/message-streams/alerts"],
			["POST", "/message-streams/alerts/archive"],
			["POST", "/message-streams/alerts/unarchive"],
		],
	);
	assert.equal(requests[0].query.get("MessageStreamType"), "Transactional");
	assert.equal(requests[0].query.get("IncludeArchivedStreams"), "true");
	assert.equal(JSON.parse(requests[2].body).ID, "alerts");
	assert.equal(JSON.parse(requests[3].body).Name, "Updated");
	assert.deepEqual(JSON.parse(requests[4].body), {});
	assert.deepEqual(JSON.parse(requests[5].body), {});
	process.stdout.write("Pinned SDK stream request serialization passed.\n");
})().catch((error) => {
	process.stderr.write(String(error.stack || error) + "\n");
	process.exitCode = 1;
});
