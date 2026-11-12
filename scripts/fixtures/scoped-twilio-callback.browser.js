/* Run only against the disposable local-account callback fixture on ports 8048/8248/19048. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = "http://127.0.0.1:8048";
	check(new URL(page.url()).origin === origin, "Use only the disposable callback workspace.");
	const fixture = await (await page.request.get("http://127.0.0.1:19048/fixture")).json();
	check(fixture.fixture === "mim-devlab-scoped-callback-test", "The synthetic receiver is missing.");
	await page.goto(origin + "/auth/login");
	await page.getByLabel("Username").fill("admin");
	await page.getByLabel("Password").fill("synthetic-callback-admin-password");
	await page.getByRole("button", { name: "Sign in" }).click();
	await page.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
	const call = async (method, path, data) => {
		const response = await page.request.fetch(origin + path, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic setup failed (${response.status()}).`);
		const text = await response.text();
		return text ? JSON.parse(text) : null;
	};
	const group = await call("POST", "/api/v1/groups", { name: "Synthetic callback group" });
	const entries = [];
	for (const name of ["Approved callback project", "Other project"]) {
		const project = await call("POST", `/api/v1/groups/${group.id}/projects`, { name });
		const environment = (await call("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
		const token = await call("POST", `/api/v1/environments/${environment.id}/tokens`, { name: "Synthetic callback token", role: "developer", ttl_seconds: 3600 });
		entries.push({ environment, secret: token.secret });
	}
	const configured = await page.request.post("http://127.0.0.1:19048/configure", { data: { environment: entries[0].environment.id, key: entries[0].secret } });
	check(configured.status() === 204, "Synthetic receiver was not configured.");
	const send = async (entry, callback) => page.request.post("http://127.0.0.1:8248/2010-04-01/Accounts/ACsynthetic/Messages.json", {
		headers: { Authorization: `Basic ${Buffer.from(`ACsynthetic:${entry.secret}`).toString("base64")}` },
		form: { From: "+15550001111", To: "+15552223333", Body: "Synthetic code 123456", StatusCallback: callback },
	});
	const deniedProject = await send(entries[1], "http://127.0.0.1:19080/status");
	check(deniedProject.status() === 403, "Another environment used the approved destination.");
	const deniedPath = await send(entries[0], "http://127.0.0.1:19080/not-approved");
	check(deniedPath.status() === 403, "A different callback URL was accepted.");
	for (const [protocol, target] of [["http", "http://127.0.0.1:19080/status"], ["https", "https://127.0.0.1:19081/status"]]) {
		const response = await send(entries[0], target);
		check(response.status() === 201, `Synthetic ${protocol} capture failed (${response.status()}).`);
		const wanted = protocol === "http" ? 3 : 6;
		let events = [];
		for (let count = 0; count < 100; count++) {
			events = await (await page.request.get("http://127.0.0.1:19048/events")).json();
			if (events.length >= wanted) break;
			await page.waitForTimeout(100);
		}
		const current = events.slice(wanted - 3, wanted);
		check(current.length === 3 && current.every((event) => event.signed && event.protocol === protocol), `${protocol} callbacks were missing or incorrectly signed.`);
		check(current.map((event) => event.status).join(",") === "queued,sent,delivered", `${protocol} callback order was wrong.`);
	}
	const first = await call("GET", `/api/v1/environments/${entries[0].environment.id}/sms`);
	const second = await call("GET", `/api/v1/environments/${entries[1].environment.id}/sms`);
	check(first.messages.length === 2 && second.messages.length === 0, "Denied callbacks were captured or environments mixed.");
	return { result: "PASS", checks: ["local-account credentials", "HTTP callback", "trusted HTTPS callback", "independent signatures", "ordered statuses", "wrong URL denied", "cross-environment denied"] };
}
