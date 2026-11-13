// Run only against the disposable open workspace on 8063/1863 with a 2s simulation delay.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");

const origin = "http://127.0.0.1:8063";
const captureOrigin = "http://127.0.0.1:1863";
const account = "ACsynthetic";
const statePath = process.env.TWILIO_FETCH_STATE;
const mode = process.argv[2];
if (!["seed", "verify"].includes(mode) || !statePath || !path.isAbsolute(statePath)) {
	throw new Error("Select seed or verify and set an absolute TWILIO_FETCH_STATE path.");
}

async function api(method, target, payload, expected = 200) {
	const response = await fetch(origin + target, {
		method,
		headers: { Origin: origin, "Content-Type": "application/json" },
		body: payload === undefined ? undefined : JSON.stringify(payload),
	});
	assert.equal(response.status, expected, `Synthetic setup returned ${response.status}`);
	const body = await response.text();
	return body ? JSON.parse(body) : null;
}

async function read(environment, sid) {
	const response = await fetch(captureOrigin + `/2010-04-01/Accounts/${account}/Messages/${sid}.json`, {
		headers: { "X-DevLab-Environment": environment },
	});
	assert.equal(response.status, 200);
	assert.equal(response.headers.get("x-mim-devlab-simulation"), "true");
	assert.equal(response.headers.get("cache-control"), "no-store");
	return response.json();
}

async function verify(state) {
	const good = await read(state.environment, state.good);
	const bad = await read(state.environment, state.bad);
	assert.equal(good.status, "delivered");
	assert.equal(bad.status, "undelivered");
	assert.equal(bad.error_code, 30003);
	assert.equal(good.body, "Synthetic runtime success");
	assert.equal(bad.body, "Synthetic runtime failure");
	const search = await api(
		"GET",
		`/api/v1/environments/${state.environment}/sms?query=${encodeURIComponent(state.good)}`,
	);
	assert.deepEqual(
		search.messages.map((message) => message.ID),
		[state.good],
	);
}

async function main() {
	let state;
	if (mode === "seed") {
		const group = await api("POST", "/api/v1/groups", { name: `Twilio runtime ${Date.now()}` }, 201);
		const project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "Synthetic status" }, 201);
		const environment = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0].id;
		const send = async (to, body) => {
			const response = await fetch(captureOrigin + `/2010-04-01/Accounts/${account}/Messages.json`, {
				method: "POST",
				headers: { "Content-Type": "application/x-www-form-urlencoded", "X-DevLab-Environment": environment },
				body: new URLSearchParams({ From: "+15550001111", To: to, Body: body }),
			});
			assert.equal(response.status, 201);
			const message = await response.json();
			assert.equal(message.status, "queued");
			assert.match(message.sid, /^SM[0-9a-f]{32}$/);
			return message.sid;
		};
		state = {
			environment,
			good: await send("+15552223333", "Synthetic runtime success"),
			bad: await send("+15005550011", "Synthetic runtime failure"),
		};
		const seen = new Set();
		const deadline = Date.now() + 15000;
		while (Date.now() < deadline) {
			const good = await read(environment, state.good);
			seen.add(good.status);
			if (good.status === "delivered" && (await read(environment, state.bad)).status === "undelivered") break;
			await new Promise((resolve) => setTimeout(resolve, 100));
		}
		assert.ok(
			seen.has("queued") && seen.has("sent") && seen.has("delivered"),
			"The simulator did not expose each expected state",
		);
		await verify(state);
		fs.writeFileSync(statePath, JSON.stringify(state), { flag: "wx", mode: 0o600 });
	} else {
		state = JSON.parse(fs.readFileSync(statePath, "utf8"));
		await verify(state);
	}
	console.log(`PASS: ${mode} simulated success, failure and SID search`);
}

main().catch((error) => {
	console.error(error);
	process.exitCode = 1;
});
