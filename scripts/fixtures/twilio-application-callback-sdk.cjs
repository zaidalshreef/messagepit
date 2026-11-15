// Run only inside the disposable, network-isolated verifier.
const assert = require("node:assert/strict");
const http = require("node:http");
const path = require("node:path");

if (process.env.DEVLAB_SMS_APPLICATION_FIXTURE !== "1")
	throw new Error("Use the isolated application callback verifier.");
const sdk = path.join("/sdk", "node_modules", "twilio");
assert.equal(require(path.join(sdk, "package.json")).version, "6.3.0");
const twilio = require(sdk);
const RequestClient = require(path.join(sdk, "lib", "base", "RequestClient"));
const account = "AC00000000000000000000000000000001";
const application = "AP00000000000000000000000000000001";
const secret = "synthetic-sms-application-secret";
const transport = new RequestClient({ keepAlive: false });
const api = twilio(account, secret, {
	httpClient: {
		request(options) {
			const target = new URL(options.uri);
			assert.equal(target.origin, "https://api.twilio.com");
			assert.equal(target.pathname, `/2010-04-01/Accounts/${account}/Messages.json`);
			assert.ok(["get", "post"].includes(options.method.toLowerCase()));
			options.uri = "http://127.0.0.1:8200" + target.pathname + target.search;
			return transport.request(options);
		},
	},
});

async function ready() {
	for (let attempt = 0; attempt < 120; attempt++) {
		try {
			if ((await fetch("http://127.0.0.1:8025/readyz")).ok) return;
		} catch {}
		await new Promise((resolve) => setTimeout(resolve, 250));
	}
	throw new Error("Disposable workspace did not become ready");
}

async function main() {
	await ready();
	const events = [];
	let resolveEvents;
	const allEvents = new Promise((resolve) => {
		resolveEvents = resolve;
	});
	const receiver = http.createServer((req, res) => {
		let raw = "";
		req.setEncoding("utf8");
		req.on("data", (chunk) => {
			raw += chunk;
		});
		req.on("end", () => {
			const fields = Object.fromEntries(new URLSearchParams(raw));
			events.push({
				status: fields.MessageStatus,
				id: fields.MessageSid,
				signed: twilio.validateRequest(secret, req.headers["x-twilio-signature"] || "", callbackURL, fields),
			});
			res.writeHead(204).end();
			if (events.length === 3) resolveEvents();
		});
	});
	await new Promise((resolve) => receiver.listen(0, "127.0.0.1", resolve));
	const callbackURL = `http://127.0.0.1:${receiver.address().port}/status`;
	try {
		const input = { from: "+15550001111", to: "+15552223333", body: "Synthetic callback" };
		for (const options of [{ applicationSid: application }, { applicationSid: application, statusCallback: "" }]) {
			await assert.rejects(
				api.messages.create({ ...input, ...options }),
				(error) =>
					error.status === 400 &&
					error.message.includes("ApplicationSid requires an explicit StatusCallback"),
			);
		}
		const created = await api.messages.create({
			...input,
			applicationSid: application,
			statusCallback: callbackURL,
		});
		let timer;
		try {
			await Promise.race([
				allEvents,
				new Promise((_, reject) => {
					timer = setTimeout(() => reject(new Error("Callbacks timed out")), 5000);
				}),
			]);
		} finally {
			clearTimeout(timer);
		}
		assert.deepEqual(
			events.map((event) => event.status),
			["queued", "sent", "delivered"],
		);
		assert.ok(events.every((event) => event.id === created.sid && event.signed));
		const captures = await api.messages.list({ limit: 10 });
		assert.deepEqual(
			captures.map((message) => message.sid),
			[created.sid],
		);
		console.log("PASS: SDK rejects unresolved application callbacks and uses the explicit signed receiver");
	} finally {
		await new Promise((resolve) => receiver.close(resolve));
	}
}

main().catch((error) => {
	console.error(error.message);
	process.exitCode = 1;
});
