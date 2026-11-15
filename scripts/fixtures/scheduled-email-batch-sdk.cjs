// Run only in the network-isolated synthetic workspace created by its wrapper.
const assert = require("node:assert/strict");
const path = require("node:path");

const mode = process.argv[2];
const sdkPrefix = process.env.SENDGRID_SDK_DIR;
if (!["standalone", "open", "local"].includes(mode) || !sdkPrefix || !path.isAbsolute(sdkPrefix)) {
	throw new Error("A disposable mode and absolute SDK directory are required.");
}
const origin = "http://127.0.0.1:8025";
const captureOrigin = "http://127.0.0.1:8100";
const mail = require(path.join(sdkPrefix, "node_modules", "@sendgrid", "mail"));
const { Client } = require(path.join(sdkPrefix, "node_modules", "@sendgrid", "client"));
const version = require(path.join(sdkPrefix, "node_modules", "@sendgrid", "mail", "package.json")).version;

async function main() {
	for (let attempt = 0; ; attempt++) {
		try {
			if ((await fetch(origin + "/readyz")).ok) break;
		} catch {
			/* The disposable application is starting. */
		}
		if (attempt >= 90) throw new Error("Disposable workspace did not become ready.");
		await new Promise((resolve) => setTimeout(resolve, 500));
	}
	let cookie = "";
	if (mode === "local") {
		const response = await fetch(origin + "/auth/login", {
			method: "POST",
			redirect: "manual",
			headers: { Origin: origin, "Content-Type": "application/x-www-form-urlencoded" },
			body: new URLSearchParams({ username: "admin", password: "synthetic-email-admin-password" }),
		});
		assert.equal(response.status, 303, "Synthetic login failed.");
		cookie = response.headers.get("set-cookie")?.split(";", 1)[0] || "";
		assert.ok(cookie.startsWith("messagepit_session="), "Synthetic session was not issued.");
	}
	async function api(method, target, payload, expected = 200) {
		const headers = { Origin: origin };
		if (cookie) headers.Cookie = cookie;
		if (payload !== undefined) headers["Content-Type"] = "application/json";
		const response = await fetch(origin + target, {
			method,
			headers,
			body: payload === undefined ? undefined : JSON.stringify(payload),
		});
		assert.equal(response.status, expected, `Synthetic management request returned ${response.status}.`);
		const text = await response.text();
		return response.ok && text ? JSON.parse(text) : null;
	}
	let env = "",
		other = "",
		writer,
		viewer,
		otherWriter;
	if (mode !== "standalone") {
		const group = await api("POST", "/api/v1/groups", { name: "Synthetic batch scheduling" }, 201);
		const environments = [];
		for (const name of ["Allowed", "Other"]) {
			const project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name }, 201);
			environments.push((await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0].id);
		}
		[env, other] = environments;
		if (mode === "local") {
			const issue = (target, role) =>
				api(
					"POST",
					`/api/v1/environments/${target}/tokens`,
					{ name: "SDK fixture", role, ttl_seconds: 3600 },
					201,
				);
			writer = await issue(env, "developer");
			viewer = await issue(env, "viewer");
			otherWriter = await issue(other, "developer");
		}
	}
	const base = mode === "standalone" ? "/api/v1" : `/api/v1/environments/${env}`;
	const client = new Client();
	const setLocalKey = (secret) => {
		client.setApiKey(secret);
		client.setDefaultRequest("baseUrl", captureOrigin + "/");
	};
	setLocalKey(writer?.secret || "SG.synthetic-test-key");
	if (mode === "open") client.setDefaultHeader("X-DevLab-Environment", env);
	const rawRequest = client.request.bind(client);
	client.request = (options, ...args) => {
		const target = new URL(options.url, client.defaultRequest.baseUrl);
		assert.equal(target.origin, captureOrigin, "SDK attempted a non-local host.");
		assert.ok(
			/^\/v3\/(mail\/(send|batch)(\/[^/]+)?|user\/scheduled_sends(\/[^/]+)?)$/.test(target.pathname),
			"SDK attempted an unexpected endpoint.",
		);
		return rawRequest(options, ...args);
	};
	mail.setClient(client);
	async function sdk(method, url, body, expected) {
		try {
			const [response, payload] = await client.request({ method, url, ...(body === undefined ? {} : { body }) });
			assert.equal(response.statusCode, expected, "Unexpected compatible API response.");
			return payload;
		} catch (error) {
			if (error.code === expected) return null;
			throw error;
		}
	}
	const created = await sdk("POST", "/v3/mail/batch", undefined, 201);
	assert.ok(typeof created?.batch_id === "string" && created.batch_id, "Batch ID was not issued.");
	const id = created.batch_id;
	const valid = await sdk("GET", `/v3/mail/batch/${encodeURIComponent(id)}`, undefined, 200);
	assert.equal(valid.batch_id, id);
	if (viewer) {
		setLocalKey(viewer.secret);
		assert.equal((await sdk("GET", `/v3/mail/batch/${encodeURIComponent(id)}`, undefined, 200)).batch_id, id);
		await sdk("POST", "/v3/user/scheduled_sends", { batch_id: id, status: "pause" }, 401);
		setLocalKey(writer.secret);
	}
	if (other) {
		if (mode === "open") client.setDefaultHeader("X-DevLab-Environment", other);
		else setLocalKey(otherWriter.secret);
		await sdk("GET", `/v3/mail/batch/${encodeURIComponent(id)}`, undefined, 400);
		if (mode === "open") client.setDefaultHeader("X-DevLab-Environment", env);
		else setLocalKey(writer.secret);
	}
	const now = Math.floor(Date.now() / 1000);
	const first = {
		from: "sender@example.test",
		subject: "Synthetic batch",
		text: "Synthetic content",
		batchId: id,
		sendAt: now + 1200,
		personalizations: [
			{ to: "future-a@example.test", subject: "Batch future A" },
			{ to: "immediate@example.test", subject: "Batch immediate", sendAt: now - 60 },
		],
	};
	assert.equal((await mail.send(first))[0].statusCode, 202);
	assert.equal(
		(
			await mail.send({
				from: "sender@example.test",
				to: "future-b@example.test",
				subject: "Batch future B",
				text: "Synthetic",
				batchId: id,
				sendAt: now + 1800,
			})
		)[0].statusCode,
		202,
	);
	let scheduled = (await api("GET", base + "/scheduled-emails")).scheduled;
	assert.equal(scheduled.length, 2, "Two requests did not create two scheduled entries.");
	assert.ok(
		scheduled.every((item) => item.batch_id === id && !item.batch_status),
		"Entries were not grouped as active.",
	);
	assert.deepEqual(
		(await api("GET", base + "/messages")).messages.map((item) => item.Subject),
		["Batch immediate"],
	);
	await sdk("POST", "/v3/user/scheduled_sends", { batch_id: id, status: "pause" }, 201);
	scheduled = (await api("GET", base + "/scheduled-emails")).scheduled;
	assert.ok(
		scheduled.every((item) => item.batch_status === "pause"),
		"Pause did not reach the shared queue.",
	);
	const immediate = {
		from: "sender@example.test",
		to: "paused@example.test",
		subject: "Batch direct",
		text: "Synthetic",
		batchId: id,
	};
	let pausedStatus;
	try {
		await mail.send(immediate);
	} catch (error) {
		pausedStatus = error.code;
	}
	assert.equal(pausedStatus, 400, "A paused batch allowed an immediate capture.");
	assert.equal(
		(await api("GET", base + "/messages")).messages.length,
		1,
		"Rejected immediate request created a capture.",
	);
	const controlled = await sdk("GET", "/v3/user/scheduled_sends", undefined, 200);
	assert.ok(controlled.some((item) => item.batch_id === id && item.status === "pause"));
	await sdk("PATCH", `/v3/user/scheduled_sends/${encodeURIComponent(id)}`, { status: "cancel" }, 204);
	assert.ok((await api("GET", base + "/scheduled-emails")).scheduled.every((item) => item.batch_status === "cancel"));
	await sdk("DELETE", `/v3/user/scheduled_sends/${encodeURIComponent(id)}`, undefined, 204);
	await api(
		"PATCH",
		base + `/scheduled-email-batches/${encodeURIComponent(id)}`,
		{ expected_status: "", status: "pause" },
		204,
	);
	await api(
		"PATCH",
		base + `/scheduled-email-batches/${encodeURIComponent(id)}`,
		{ expected_status: "", status: "cancel" },
		409,
	);
	await api(
		"PATCH",
		base + `/scheduled-email-batches/${encodeURIComponent(id)}`,
		{ expected_status: "pause", status: "cancel" },
		204,
	);
	await api(
		"PATCH",
		base + `/scheduled-email-batches/${encodeURIComponent(id)}`,
		{ expected_status: "pause", status: "" },
		409,
	);
	await api(
		"PATCH",
		base + `/scheduled-email-batches/${encodeURIComponent(id)}`,
		{ expected_status: "cancel", status: "" },
		204,
	);
	assert.equal((await mail.send(immediate))[0].statusCode, 202, "An active batch rejected an immediate request.");
	scheduled = (await api("GET", base + "/scheduled-emails")).scheduled;
	assert.ok(
		scheduled.every((item) => !item.batch_status),
		"Resume did not reach the shared queue.",
	);
	for (const item of scheduled) await api("DELETE", base + "/scheduled-emails/" + item.id, undefined, 204);
	assert.equal((await api("GET", base + "/scheduled-emails")).scheduled.length, 0);
	if (writer) {
		await api("DELETE", base + "/tokens/" + writer.token.id, undefined, 204);
		await sdk("GET", `/v3/mail/batch/${encodeURIComponent(id)}`, undefined, 401);
	}
	console.log(
		JSON.stringify({
			result: "PASS",
			mode,
			sdkVersion: version,
			checks: [
				"batch creation",
				"mixed immediate and grouped scheduling",
				"pause",
				"cancel",
				"resume",
				"stale UI protection",
				"cleanup",
				...(other ? ["scope"] : []),
				...(viewer ? ["viewer access"] : []),
			],
		}),
	);
}

main().catch((error) => {
	console.error(error.message);
	process.exitCode = 1;
});
