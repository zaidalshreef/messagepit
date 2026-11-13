/* Run only against the disposable local-account workspace on 127.0.0.1:18040. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(origin === "http://127.0.0.1:18040", "Use only the disposable local-account workspace.");
	const login = async (target, username, password) => {
		await target.goto(origin + "/auth/login");
		await target.getByLabel("Username").fill(username);
		await target.getByLabel("Password").fill(password);
		await target.getByRole("button", { name: "Sign in" }).click();
		await target.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
	};
	await login(page, "admin", "synthetic-otp-admin-password");
	const api = async (method, path, data) => {
		const response = await page.request.fetch(origin + path, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic setup returned HTTP ${response.status()}.`);
		const body = await response.text();
		return body ? JSON.parse(body) : null;
	};
	await api("POST", "/api/v1/local-users", { username: "format-viewer", password: "synthetic-otp-viewer-password" });
	const group = await api("POST", "/api/v1/groups", { name: "Verification format fixture" });
	await api("POST", `/api/v1/groups/${group.id}/members`, { subject: "format-viewer" });
	const visible = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "Visible format project" });
	await api("POST", `/api/v1/projects/${visible.id}/members`, { subject: "format-viewer", role: "viewer" });
	const hidden = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "Hidden format project" });
	const environments = [];
	for (const project of [visible, hidden]) {
		const environment = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0];
		const token = await api("POST", `/api/v1/environments/${environment.id}/tokens`, { name: "Synthetic writer", role: "developer", ttl_seconds: 3600 });
		environments.push({ id: environment.id, token: token.secret });
	}
	const capture = async (index, correlation, body) => {
		const response = await page.request.post("http://127.0.0.1:18240/2010-04-01/Accounts/ACsynthetic/Messages.json", {
			headers: { Authorization: `Basic ${Buffer.from(`ACsynthetic:${environments[index].token}`).toString("base64")}`, "X-MessagePit-Correlation-ID": correlation },
			form: { From: "+15550001111", To: "+15552223333", Body: body },
		});
		check(response.status() === 201, "Synthetic scoped SMS capture failed.");
		return (await response.json()).sid;
	};
	const split = await capture(0, "format-run", "OTP: 1234-5678");
	await capture(0, "format-run", "OTP: 654321");
	const alpha = await capture(0, "alpha-run", "OTP: ABC-1234");
	await capture(0, "alpha-run", "OTP: 654321");
	const valid = await capture(0, "valid-run", "OTP: 004201 expires in 5 minutes");
	const privateRecord = await capture(1, "format-run", "OTP: 999999");
	const viewer = await page.context().browser().newContext({ viewport: { width: 390, height: 844 } });
	try {
		const target = await viewer.newPage();
		await login(target, "format-viewer", "synthetic-otp-viewer-password");
		const base = `/api/v1/environments/${environments[0].id}`;
		const hiddenBase = `/api/v1/environments/${environments[1].id}`;
		for (const path of [`${base}/sms/${split}/otp`, `${base}/sms/${alpha}/otp`, `${base}/correlations/format-run/otp?kind=sms`, `${base}/correlations/alpha-run/otp?kind=sms`]) {
			const result = await target.request.get(origin + path);
			check(result.status() === 422 && (await result.text()) === "Unsupported verification code format\n" && result.headers()["cache-control"] === "no-store", "An authorized lookup returned a partial code.");
		}
		const normal = await target.request.get(origin + `${base}/sms/${valid}/otp`);
		check(normal.status() === 200 && (await normal.json()).code === "004201", "A valid scoped code could not be retrieved.");
		for (const path of [`${hiddenBase}/sms/${privateRecord}/otp`, `${hiddenBase}/sms/${split}/otp`, `${hiddenBase}/correlations/format-run/otp?kind=sms`]) {
			check((await target.request.get(origin + path)).status() === 404, "A viewer accessed another environment.");
		}
		await target.goto(origin + `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(visible.id)}&environment=${encodeURIComponent(environments[0].id)}`);
		await target.getByRole("button", { name: "SMS", exact: true }).click();
		await target.getByRole("button", { name: /1234-5678/ }).click();
		await target.getByRole("button", { name: "Find verification code" }).click();
		await target.getByText("This verification code uses an unsupported format. Check the message for the full code.").waitFor();
		await api("DELETE", `/api/v1/projects/${visible.id}/members`, { subject: "format-viewer" });
		for (const path of [`${base}/sms/${split}/otp`, `${base}/correlations/format-run/otp?kind=sms`]) {
			check((await target.request.get(origin + path)).status() === 404, "A revoked viewer retained code access.");
		}
	} finally {
		await viewer.close();
	}
	return { result: "PASS", checks: ["local sign-in", "scoped SMS capture", "direct and correlated formats", "other project denied", "revoked role denied", "mobile feedback"] };
}
