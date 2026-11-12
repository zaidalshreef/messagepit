/* Run with playwright-cli against the synthetic local-auth fixture. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const current = new URL(page.url());
	check(current.hostname === "127.0.0.1", "This test requires a loopback application.");
	const adminContext = await page.context().browser().newContext();
	try {
		const adminPage = await adminContext.newPage();
		const login = async (target, user, password) => {
			await target.goto(current.origin + "/auth/login");
			await target.getByLabel("Username").fill(user);
			await target.getByLabel("Password").fill(password);
			await target.getByRole("button", { name: "Sign in" }).click();
			await target.waitForURL((url) => !url.pathname.startsWith("/auth/login"));
		};
		await login(adminPage, "admin", "synthetic-cid-admin-password");
		const getJSON = async (path) => {
			const response = await adminPage.request.get(current.origin + path);
			check(response.ok(), "Synthetic administrator request failed.");
			return response.json();
		};
		const group = (await getJSON("/api/v1/groups")).groups.find((item) => item.name === "CID test group");
		const projects = (await getJSON(`/api/v1/groups/${group.id}/projects`)).projects;
		const visible = projects.find((item) => item.name === "CID visible project");
		const hidden = projects.find((item) => item.name === "CID hidden project");
		const visibleEnv = (await getJSON(`/api/v1/projects/${visible.id}/environments`)).environments[0];
		const hiddenEnv = (await getJSON(`/api/v1/projects/${hidden.id}/environments`)).environments[0];
		const visibleBase = `/api/v1/environments/${visibleEnv.id}/messages`;
		const hiddenBase = `/api/v1/environments/${hiddenEnv.id}/messages`;
		const visibleItem = (await getJSON(visibleBase)).messages.find((item) => item.Subject === "Authorized CID capture");
		const hiddenItem = (await getJSON(hiddenBase)).messages.find((item) => item.Subject === "Hidden CID capture");
		const visibleMessage = await getJSON(`${visibleBase}/${visibleItem.ID}`);
		const hiddenMessage = await getJSON(`${hiddenBase}/${hiddenItem.ID}`);
		const visiblePart = `${visibleBase}/${visibleItem.ID}/part/${visibleMessage.Inline[0].PartID}/preview`;
		const hiddenPart = `${hiddenBase}/${hiddenItem.ID}/part/${hiddenMessage.Inline[0].PartID}/preview`;

		await login(page, "cid-viewer", "synthetic-cid-viewer-password");
		await page.goto(current.origin + "/projects");
		await page.getByRole("button", { name: /Authorized CID capture/ }).click();
		await page.waitForFunction(() => document.querySelector('iframe[title="Email preview"]')?.getAttribute("srcdoc")?.includes("data:image/gif;base64,"), null, { timeout: 5000 });
		const iframe = page.locator('iframe[title="Email preview"]');
		const frame = await (await iframe.elementHandle()).contentFrame();
		await frame.waitForFunction(() => document.querySelector('img[alt="Protected logo"]')?.naturalWidth === 1, null, { timeout: 5000 });
		check((await page.getByText("Hidden CID capture").count()) === 0, "Another project appeared in the inbox.");
		const deniedOther = await page.request.get(current.origin + hiddenPart);
		check(deniedOther.status() === 404 && !(await deniedOther.text()).includes("GIF89a"), "Another project image was exposed.");

		await page.getByRole("button", { name: "Plain text", exact: true }).click();
		let release;
		let started;
		const startedPromise = new Promise((resolve) => { started = resolve; });
		const held = new Promise((resolve) => { release = resolve; });
		await page.route((url) => url.origin === current.origin && url.pathname === visiblePart, async (route) => { started(); await held; await route.continue(); });
		await page.getByRole("button", { name: "Preview", exact: true }).click();
		await startedPromise;
		const revoke = await adminPage.request.delete(current.origin + `/api/v1/projects/${visible.id}/members`, { headers: { Origin: current.origin }, data: { subject: "cid-viewer" } });
		check(revoke.status() === 204, "Synthetic grant revocation failed.");
		const deniedResponse = page.waitForResponse((response) => new URL(response.url()).pathname === visiblePart && response.status() === 404);
		release();
		await deniedResponse;
		await page.getByText("Some embedded images could not be displayed.").waitFor();
		check((await page.frameLocator('iframe[title="Email preview"]').locator('img[alt="Protected logo"]').getAttribute("src")) === null, "An image loaded after project access was revoked.");
		return { result: "PASS", checks: ["local sign-in", "authorized CID", "cross-project denial", "revocation before part response"] };
	} finally {
		await adminContext.close();
	}
}
