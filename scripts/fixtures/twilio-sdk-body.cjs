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
	const foreignViewer = await api(
		"POST",
		`/api/v1/environments/${other}/tokens`,
		{ name: "Synthetic other viewer", role: "viewer", ttl_seconds: 3600 },
		201,
	);
	function client(secret) {
		const transport = new RequestClient({ keepAlive: false });
		return twilio(account, secret, {
			httpClient: {
				request(options) {
					const target = new URL(options.uri);
					assert.equal(target.origin, "https://api.twilio.com", "SDK attempted an unexpected host");
					const collection = `/2010-04-01/Accounts/${account}/Messages`;
					const method = options.method.toLowerCase();
					const isCreate = method === "post" && target.pathname === collection + ".json";
					const isFetch =
						method === "get" &&
						target.pathname.startsWith(collection + "/") &&
						/^[A-Za-z0-9]+\.json$/.test(target.pathname.slice(collection.length + 1));
					assert.ok(isCreate || isFetch, "SDK attempted an unexpected operation");
					options.uri = captureOrigin + target.pathname + target.search;
					options.headers["X-DevLab-Environment"] = other;
					return transport.request(options);
				},
			},
		});
	}
	const writerClient = client(writer.secret);
	const viewerClient = client(viewer.secret);
	const foreignClient = client(foreignViewer.secret);
	for (const body of [
		"  First line\nSecond line  ",
		"\tرمز التحقق: 123456\r\n\nتابع هنا\u00a0",
		"\n<script>synthetic</script> 🙂\t",
	]) {
		const message = await writerClient.messages.create({ from: sender, to: destination, body });
		assert.equal(message.body, body, "SDK response changed SMS body whitespace");
		const fetched = await writerClient.messages(message.sid).fetch();
		assert.equal(fetched.body, body, "SDK fetch changed the SMS body");
		assert.equal(fetched.sid, message.sid, "SDK fetch returned a different message");
		assert.equal(fetched.status, "delivered", "SDK fetch did not return the simulated terminal status");
		assert.match(message.sid, /^SM[0-9a-f]{32}$/, "SMS SID does not match Twilio's shape");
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
	assert.match(withBody.sid, /^MM[0-9a-f]{32}$/, "MMS SID does not match Twilio's shape");
	const fetchedMedia = await viewerClient.messages(withBody.sid).fetch();
	assert.equal(fetchedMedia.numMedia, "2", "Viewer SDK fetch lost the media count");
	assert.equal(fetchedMedia.body, "Synthetic MMS", "Viewer SDK fetch lost the message body");
	let foreignFetchStatus;
	try {
		await foreignClient.messages(withBody.sid).fetch();
	} catch (error) {
		foreignFetchStatus = error.status;
	}
	assert.equal(foreignFetchStatus, 404, "A viewer fetched a capture from another environment");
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
	const messagingServiceSid = "MG0123456789abcdef0123456789abcdef";
	const serviceOnly = await writerClient.messages.create({
		messagingServiceSid,
		to: destination,
		body: "Synthetic service sender",
	});
	assert.equal(serviceOnly.status, "accepted", "Service-selected sender returned the wrong initial state");
	assert.equal(serviceOnly.from, null, "Simulator invented a sender");
	assert.equal(serviceOnly.messagingServiceSid, messagingServiceSid, "SDK response lost the service ID");
	const fetchedService = await viewerClient.messages(serviceOnly.sid).fetch();
	assert.equal(fetchedService.messagingServiceSid, messagingServiceSid, "SDK fetch lost the service ID");
	assert.equal(fetchedService.from, null, "SDK fetch invented a service sender");
	const storedService = await api("GET", `/api/v1/environments/${env}/sms/${serviceOnly.sid}`);
	assert.equal(storedService.From, "", "Stored capture invented a sender");
	assert.equal(storedService.MessagingServiceSID, messagingServiceSid, "Stored capture lost the service ID");
	const serviceAsViewer = await fetch(origin + `/api/v1/environments/${env}/sms/${serviceOnly.sid}`, {
		headers: viewerHeaders,
	});
	assert.equal(serviceAsViewer.status, 200, "Viewer could not inspect the service capture");
	assert.equal(
		(await serviceAsViewer.json()).MessagingServiceSID,
		messagingServiceSid,
		"Viewer saw a different service ID",
	);
	const hiddenService = await fetch(origin + `/api/v1/environments/${other}/sms/${serviceOnly.sid}`, {
		headers: viewerHeaders,
	});
	assert.equal(hiddenService.status, 404, "Viewer reached a service capture in another environment");
	const serviceMedia = await writerClient.messages.create({
		messagingServiceSid,
		to: destination,
		mediaUrl: [media[0]],
	});
	assert.equal(serviceMedia.status, "accepted", "Service media request returned the wrong initial state");
	assert.equal(serviceMedia.numMedia, "1", "Service media request lost its media count");
	const storedServiceMedia = await api("GET", `/api/v1/environments/${env}/sms/${serviceMedia.sid}`);
	assert.equal(
		storedServiceMedia.MessagingServiceSID,
		messagingServiceSid,
		"Service media capture lost its service ID",
	);
	assert.deepEqual(storedServiceMedia.MediaURLs, [media[0]], "Service media capture lost its URL");
	const serviceAndSender = await writerClient.messages.create({
		messagingServiceSid,
		from: sender,
		to: destination,
		body: "Synthetic explicit sender",
	});
	assert.equal(serviceAndSender.status, "queued", "Explicit sender returned the wrong initial state");
	assert.equal(serviceAndSender.from, sender, "SDK response lost the explicit sender");
	assert.equal(serviceAndSender.messagingServiceSid, messagingServiceSid, "SDK response lost the service ID");
	for (const options of [
		{ messagingServiceSid: "MGinvalid" },
		{ messagingServiceSid, contentSid: "HX0123456789abcdef0123456789abcdef" },
		{ messagingServiceSid, scheduleType: "fixed", sendAt: new Date("2030-01-01T00:00:00Z") },
	]) {
		let status;
		try {
			await writerClient.messages.create({
				...options,
				from: sender,
				to: destination,
				body: "Synthetic rejected",
			});
		} catch (error) {
			status = error.status;
		}
		assert.equal(status, 400, "Unsupported or invalid service request was not rejected");
	}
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
	let revokedFetchStatus;
	try {
		await writerClient.messages(withBody.sid).fetch();
	} catch (error) {
		revokedFetchStatus = error.status;
	}
	assert.equal(revokedFetchStatus, 401, "A revoked token fetched a message");
	const visible = await api("GET", `/api/v1/environments/${env}/sms`);
	const hidden = await api("GET", `/api/v1/environments/${other}/sms`);
	assert.equal(visible.messages.length, 8, "Rejected sends changed the capture count");
	assert.equal(hidden.messages.length, 0, "A request escaped its token's environment");
	console.log(
		"PASS: Twilio Node SDK capture and fetch, simulated status, media, service sender, revocation and isolation",
	);
}

main().catch((error) => {
	console.error(error.message);
	process.exitCode = 1;
});
