// Run only against a disposable local-account runtime on 8061/1861.
const assert = require("node:assert/strict");
const path = require("node:path");

const sdkPrefix = process.env.TWILIO_SDK_DIR;
if (!sdkPrefix || !path.isAbsolute(sdkPrefix))
	throw new Error("Set TWILIO_SDK_DIR to the isolated SDK install prefix.");
const sdk = path.join(sdkPrefix, "node_modules", "twilio");
const twilio = require(sdk);
const RequestClient = require(path.join(sdk, "lib", "base", "RequestClient"));
const origin = "http://127.0.0.1:8061";
const captureOrigin = "http://127.0.0.1:1861";
const account = "AC00000000000000000000000000000001";
const destination = "+15552223333";
const sender = "+15550001111";

async function main() {
	const login = await fetch(origin + "/auth/login", {
		method: "POST",
		redirect: "manual",
		headers: { Origin: origin, "Content-Type": "application/x-www-form-urlencoded" },
		body: new URLSearchParams({
			username: "admin",
			password: "synthetic-sms-admin-password",
			return_to: "/workspace",
		}),
	});
	assert.equal(login.status, 303, "Synthetic administrator login failed");
	const cookie = login.headers.get("set-cookie")?.split(";", 1)[0];
	assert.ok(cookie?.startsWith("messagepit_session="), "Synthetic session was not issued");
	async function api(method, target, payload, expected = 200) {
		const headers = { Origin: origin, Cookie: cookie };
		if (payload !== undefined) headers["Content-Type"] = "application/json";
		const response = await fetch(origin + target, {
			method,
			headers,
			body: payload === undefined ? undefined : JSON.stringify(payload),
		});
		assert.equal(response.status, expected, `Synthetic setup or check returned ${response.status}`);
		const text = await response.text();
		return text ? JSON.parse(text) : null;
	}
	const group = await api("POST", "/api/v1/groups", { name: `SDK fixture ${Date.now()}` }, 201);
	const projects = [];
	for (const name of ["SDK visible", "SDK other"]) {
		const project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name }, 201);
		const environment = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
		projects.push({ project, environment });
	}
	const env = projects[0].environment.id;
	const other = projects[1].environment.id;
	const writer = await api(
		"POST",
		`/api/v1/environments/${env}/tokens`,
		{ name: "Synthetic SDK writer", role: "developer", ttl_seconds: 3600 },
		201,
	);
	const viewer = await api(
		"POST",
		`/api/v1/environments/${env}/tokens`,
		{ name: "Synthetic SDK viewer", role: "viewer", ttl_seconds: 3600 },
		201,
	);
	function client(secret) {
		const transport = new RequestClient({ keepAlive: false });
		return twilio(account, secret, {
			httpClient: {
				request(options) {
					const target = new URL(options.uri);
					assert.equal(target.origin, "https://api.twilio.com", "SDK attempted an unexpected host");
					assert.equal(
						target.pathname,
						`/2010-04-01/Accounts/${account}/Messages.json`,
						"SDK attempted an unexpected operation",
					);
					assert.equal(options.method.toLowerCase(), "post", "SDK attempted an unexpected method");
					options.uri = captureOrigin + target.pathname + target.search;
					options.headers["X-DevLab-Environment"] = other;
					return transport.request(options);
				},
			},
		});
	}
	const writerClient = client(writer.secret);
	for (const body of [
		"  First line\nSecond line  ",
		"\tرمز التحقق: 123456\r\n\nتابع هنا\u00a0",
		"\n<script>synthetic</script> 🙂\t",
	]) {
		const message = await writerClient.messages.create({ from: sender, to: destination, body });
		assert.equal(message.body, body, "SDK response changed SMS body whitespace");
		const saved = await api("GET", `/api/v1/environments/${env}/sms/${message.sid}`);
		assert.equal(saved.Body, body, "Scoped capture changed SMS body whitespace");
	}
	const media = ["https://media.example.test/one.png?token=synthetic", "http://127.0.0.1:9999/two.pdf"];
	const withBody = await writerClient.messages.create({
		from: sender,
		to: destination,
		body: "Synthetic MMS",
		mediaUrl: media,
	});
	assert.equal(withBody.numMedia, "2", "SDK response lost the media count");
	assert.deepEqual(
		(await api("GET", `/api/v1/environments/${env}/sms/${withBody.sid}`)).MediaURLs,
		media,
		"MMS media URLs changed",
	);
	const viewerHeaders = { Authorization: `Bearer ${viewer.secret}` };
	const authorizedMedia = await fetch(origin + `/api/v1/environments/${env}/sms/${withBody.sid}`, {
		headers: viewerHeaders,
	});
	assert.equal(authorizedMedia.status, 200, "Viewer could not inspect authorized media");
	assert.deepEqual((await authorizedMedia.json()).MediaURLs, media, "Viewer saw different media URLs");
	const deniedMedia = await fetch(origin + `/api/v1/environments/${other}/sms/${withBody.sid}`, {
		headers: viewerHeaders,
	});
	assert.equal(deniedMedia.status, 404, "Viewer reached media in another environment");
	const mediaOnly = await writerClient.messages.create({ from: sender, to: destination, mediaUrl: [media[0]] });
	assert.equal(mediaOnly.numMedia, "1", "Media-only request lost its media count");
	assert.deepEqual(
		(await api("GET", `/api/v1/environments/${env}/sms/${mediaOnly.sid}`)).MediaURLs,
		[media[0]],
		"Media-only capture lost its URL",
	);
	async function rejected(sdkClient, body, expected) {
		let status;
		try {
			await sdkClient.messages.create({ from: sender, to: destination, body });
		} catch (error) {
			status = error.status;
		}
		assert.equal(status, expected, "SDK request did not receive the expected rejection");
	}
	await rejected(writerClient, " \n\t\u00a0", 400);
	await rejected(client(viewer.secret), "Synthetic viewer message", 401);
	await api("DELETE", `/api/v1/environments/${env}/tokens/${writer.token.id}`, undefined, 204);
	await rejected(writerClient, "Synthetic revoked message", 401);
	const visible = await api("GET", `/api/v1/environments/${env}/sms`);
	const hidden = await api("GET", `/api/v1/environments/${other}/sms`);
	assert.equal(visible.messages.length, 5, "Rejected sends changed the capture count");
	assert.equal(hidden.messages.length, 0, "A request escaped its token's environment");
	console.log("PASS: Twilio Node SDK body and media fidelity, rejection, revocation and environment isolation");
}

main().catch((error) => {
	console.error(error.message);
	process.exitCode = 1;
});
