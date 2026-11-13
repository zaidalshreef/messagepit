// Run only against a disposable open workspace on 8074/8174.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");

const origin = "http://127.0.0.1:8074";
const captureOrigin = "http://127.0.0.1:8174";
const statePath = process.env.BCC_FIXTURE_STATE;
const mode = process.argv[2];
if (!["seed", "verify"].includes(mode) || !statePath || !path.isAbsolute(statePath)) {
	throw new Error("Select seed or verify and set an absolute BCC_FIXTURE_STATE path.");
}

async function api(method, target, payload, expected = 200) {
	const response = await fetch(origin + target, {
		method,
		headers: { Origin: origin, "Content-Type": "application/json" },
		body: payload === undefined ? undefined : JSON.stringify(payload),
	});
	assert.equal(response.status, expected, `Synthetic API returned ${response.status}`);
	const body = await response.text();
	return body ? JSON.parse(body) : null;
}

async function verify(state) {
	const base = `/api/v1/environments/${state.environment}/messages`;
	const detail = await api("GET", `${base}/${state.id}`);
	assert.deepEqual(detail.Bcc, [{ Name: "Synthetic blind recipient", Address: "blind-reindex@example.test" }]);
	const search = await api("GET", `${base}?query=${encodeURIComponent("bcc:blind-reindex@example.test")}`);
	assert.deepEqual(
		search.messages.map((message) => message.ID),
		[state.id],
	);
	const response = await fetch(origin + `${base}/${state.id}/raw`);
	assert.equal(response.status, 200);
	const raw = await response.text();
	assert.doesNotMatch(raw, /(^|\r?\n)bcc\s*:/i);
	assert.ok(!raw.includes("blind-reindex@example.test"));
}

async function main() {
	let state;
	if (mode === "seed") {
		const group = await api("POST", "/api/v1/groups", { name: `Bcc reindex ${Date.now()}` }, 201);
		const project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "Synthetic reindex" }, 201);
		const environment = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0].id;
		const sent = await fetch(captureOrigin + "/v3/mail/send", {
			method: "POST",
			headers: { "Content-Type": "application/json", "X-DevLab-Environment": environment },
			body: JSON.stringify({
				from: { email: "sender@example.test" },
				subject: "Synthetic reindex check",
				personalizations: [
					{
						to: [{ email: "recipient@example.test" }],
						bcc: [{ email: "blind-reindex@example.test", name: "Synthetic blind recipient" }],
					},
				],
				content: [{ type: "text/plain", value: "Synthetic content" }],
			}),
		});
		assert.equal(sent.status, 202);
		const messages = (await api("GET", `/api/v1/environments/${environment}/messages`)).messages;
		assert.equal(messages.length, 1);
		state = { environment, id: messages[0].ID };
		await verify(state);
		fs.writeFileSync(statePath, JSON.stringify(state), { flag: "wx", mode: 0o600 });
	} else {
		state = JSON.parse(fs.readFileSync(statePath, "utf8"));
		await verify(state);
	}
	console.log(`PASS: ${mode} preserved the synthetic blind recipient in metadata and search, outside raw MIME`);
}

main().catch((error) => {
	console.error(error);
	process.exitCode = 1;
});
