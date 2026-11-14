/* Run only against the disposable callback workspace on ports 8049/8149/19049. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = "http://127.0.0.1:8049";
	check(new URL(page.url()).origin === origin, "Use only the disposable email callback workspace.");
	const fixture = await (await page.request.get("http://127.0.0.1:19049/fixture")).json();
	check(fixture.fixture === "mim-devlab-email-callback-test", "The synthetic receiver is missing.");
	await page.goto(origin + "/auth/login");
	await page.getByLabel("Username").fill("admin");
	await page.getByLabel("Password").fill("synthetic-callback-admin-password");
	await page.getByRole("button", { name: "Sign in" }).click();
	await page.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
	const call = async (method, path, data) => {
		const response = await page.request.fetch(origin + path, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic workspace request failed (${response.status()}).`);
		const body = await response.text();
		return body ? JSON.parse(body) : null;
	};
	const group = await call("POST", "/api/v1/groups", { name: "Synthetic email callback group" });
	const projects = [];
	for (const name of ["Email events project", "Other project"]) {
		const project = await call("POST", `/api/v1/groups/${group.id}/projects`, { name });
		const environment = (await call("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
		const token = await call("POST", `/api/v1/environments/${environment.id}/tokens`, { name: "Synthetic sender", role: "developer", ttl_seconds: 3600 });
		projects.push({ project, environment, token: token.secret });
	}
	const configured = await page.request.post("http://127.0.0.1:19049/configure", { data: { environment: projects[0].environment.id } });
	check(configured.status() === 204, "Synthetic callback policy was not configured.");
	const response = await page.request.post("http://127.0.0.1:8149/v3/mail/send", {
		headers: { Authorization: `Bearer ${projects[0].token}` },
		data: { from: { email: "sender@example.test" }, subject: "Synthetic email callback", content: [{ type: "text/plain", value: "Private synthetic body" }], personalizations: [{ to: [{ email: "one@example.test" }, { email: "two@example.test" }], bcc: [{ email: "blind@example.test" }] }] },
	});
	check(response.status() === 202, `Email capture failed (${response.status()}).`);
	let events = [];
	for (let n = 0; n < 100; n++) {
		events = await (await page.request.get("http://127.0.0.1:19049/events")).json();
		if (events.length === 12) break;
		await page.waitForTimeout(100);
	}
	check(events.length === 12 && events.every((event) => event.simulated && !event.signed), "HTTP/HTTPS events were missing or mislabeled.");
	for (const protocol of ["http", "https"]) for (const recipient of ["one@example.test", "two@example.test", "blind@example.test"]) {
		const sequence = events.filter((event) => event.protocol === protocol && event.recipient === recipient).map((event) => event.event);
		check(sequence.join(",") === "processed,delivered", "Recipient event sequence was duplicated or unordered.");
	}
	const base = `/api/v1/environments/${projects[0].environment.id}/messages`;
	const messages = (await call("GET", base)).messages;
	check(messages.length === 2, "Expected two captured emails.");
	for (const message of messages) {
		const activity = await call("GET", `${base}/${message.ID}/callback`);
		check(activity.completed === activity.total && activity.total > 0 && !/example.test|19082|19083/.test(JSON.stringify(activity)), "Callback activity exposed private fields or did not complete.");
		const denied = await page.request.get(origin + `/api/v1/environments/${projects[1].environment.id}/messages/${message.ID}/callback`);
		check(denied.status() === 404, "Callback activity crossed environments.");
	}
	await page.setViewportSize({ width: 1440, height: 1000 });
	await page.goto(origin + `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(projects[0].project.id)}&environment=${encodeURIComponent(projects[0].environment.id)}`);
	await page.getByRole("button", { name: /Synthetic email callback/ }).filter({ hasText: "one@example.test" }).click();
	const activity = page.getByRole("region", { name: "Callback activity" });
	await activity.getByRole("button", { name: "View callback activity" }).click();
	await activity.getByText("Each sequence represents one recipient and destination.").waitFor();
	check((await activity.getByText("Completed", { exact: true }).count()) === 1, "Callback counts are missing.");
	await activity.getByText("Recent attempts across the latest updated sequences:").waitFor();
	check((await activity.getByText("HTTP 204", { exact: true }).count()) > 0, "Callback attempt outcomes are missing.");
	await activity.scrollIntoViewIfNeeded();
	await page.screenshot({ path: "email-callback-desktop.png" });
	await page.route("**/messages/*/callback", (route) => route.fulfill({ status: 500, body: "synthetic failure" }));
	await activity.getByRole("button", { name: "Refresh callback activity" }).click();
	await activity.getByText("Unable to load callback activity. Try again.").waitFor();
	await page.unroute("**/messages/*/callback");
	await activity.getByRole("button", { name: "View callback activity" }).click();
	await activity.getByText("Each sequence represents one recipient and destination.").waitFor();
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark" });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	await page.getByText("يمثل كل تسلسل مستلمًا ووجهة واحدة.").waitFor();
	const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir }));
	check(layout.scroll <= layout.width && layout.dir === "rtl", "Arabic mobile callback layout overflowed.");
	await page.getByRole("region", { name: "نشاط طلبات الاستدعاء" }).scrollIntoViewIfNeeded();
	await page.screenshot({ path: "email-callback-mobile.png" });
	return { result: "PASS", checks: ["HTTP and HTTPS events", "recipient isolation", "activity and errors", "cross-project denial", "Arabic mobile"] };
}
