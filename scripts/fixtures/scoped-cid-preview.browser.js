/* Run with playwright-cli run-code --filename against the synthetic preview workspace. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => {
		if (!condition) throw new Error(message);
	};
	const current = new URL(page.url());
	check(current.hostname === "127.0.0.1", "This test requires a loopback application.");
	const partRequests = [];
	page.on("request", (request) => {
		const url = new URL(request.url());
		if (url.origin === current.origin && url.pathname.includes("/part/")) partRequests.push(url.pathname);
	});
	await page.goto(current.origin + "/projects");
	await page.getByRole("button", { name: /Synthetic delivery details/ }).click();
	const iframe = page.locator('iframe[title="Email preview"]');
	await page.waitForFunction(() => document.querySelector('iframe[title="Email preview"]')?.getAttribute("srcdoc")?.includes("data:image/gif;base64,"), null, { timeout: 5000 });
	const frame = await (await iframe.elementHandle()).contentFrame();
	await frame.waitForFunction(() => document.querySelector('img[alt="Logo"]')?.naturalWidth === 1, null, { timeout: 5000 });
	const state = await frame.locator('img[alt="Logo"]').evaluate((image) => {
		let parentAccessible;
		try { parentAccessible = Boolean(window.parent.document); } catch { parentAccessible = false; }
		return { src: image.getAttribute("src"), origin: window.origin, parentAccessible };
	});
	check(state.src.startsWith("data:image/gif;base64,") && state.origin === "null" && !state.parentAccessible, "CID image was not contained in the isolated preview.");
	check(partRequests.length === 1 && partRequests[0].includes("/environments/") && partRequests[0].includes("/messages/"), "Preview did not load exactly the referenced scoped part.");
	await page.getByRole("button", { name: "HTML source", exact: true }).click();
	check((await page.locator("#project-capture-detail pre").textContent()).includes("cid:logo@example.test"), "Original HTML source changed.");
	await page.getByRole("button", { name: /Synthetic CID edge cases/ }).click();
	await page.getByText("Some embedded images could not be displayed.").waitFor();
	await page.waitForFunction(() => document.querySelector('iframe[title="Email preview"]')?.getAttribute("srcdoc")?.includes("data:image/gif;base64,"), null, { timeout: 5000 });
	const edge = page.frameLocator('iframe[title="Email preview"]');
	for (const alt of ["Encoded image", "Second reference"]) {
		const image = edge.locator(`img[alt="${alt}"]`);
		check((await image.getAttribute("src")).startsWith("data:image/gif;base64,"), "An encoded CID did not resolve.");
	}
	for (const alt of ["Duplicate CID", "Spoofed image", "Missing CID", "Bad CID", "Oversized CID"]) {
		check((await edge.locator(`img[alt="${alt}"]`).getAttribute("src")) === null, `${alt} should not be rendered.`);
	}
	const detail = page.locator("#project-capture-detail");
	const pathFor = async (filename) => new URL(await detail.getByRole("link", { name: filename, exact: true }).getAttribute("href"), current.origin).pathname + "/preview";
	const encodedPath = await pathFor("encoded.gif");
	const spoofPath = await pathFor("spoof.png");
	check(partRequests.filter((path) => path === encodedPath).length === 1 && partRequests.includes(spoofPath), "Referenced CID parts were not loaded correctly.");
	for (const filename of ["duplicate-one.gif", "duplicate-two.gif", "oversize.gif", "unused.gif"]) {
		check(!partRequests.includes(await pathFor(filename)), `${filename} should not be requested.`);
	}
	check(!(await page.evaluate(() => window.cidEscaped === true)), "CID email content executed in the workspace.");

	await page.getByRole("button", { name: /Plain text fixture/ }).click();
	await page.getByText("Only plain text is available.").waitFor();
	await page.route((url) => url.origin === current.origin && url.pathname.includes("/messages/") && url.pathname.includes("/part/"), (route) => route.fulfill({ status: 403, body: "denied" }));
	await page.getByRole("button", { name: /Synthetic delivery details/ }).click();
	await page.getByText("Some embedded images could not be displayed.").waitFor();
	const deniedFrame = page.frameLocator('iframe[title="Email preview"]');
	check((await deniedFrame.locator('img[alt="Logo"]').getAttribute("src")) === null, "A denied image was rendered.");
	await page.unrouteAll();
	await page.getByRole("button", { name: /Plain text fixture/ }).click();
	await page.getByText("Only plain text is available.").waitFor();
	let release;
	let started;
	const startedPromise = new Promise((resolve) => { started = resolve; });
	const held = new Promise((resolve) => { release = resolve; });
	await page.route((url) => url.origin === current.origin && url.pathname.includes("/messages/") && url.pathname.includes("/part/"), async (route) => {
		started();
		await held;
		try { await route.continue(); } catch { /* The preview may have cancelled the request. */ }
	});
	await page.getByRole("button", { name: /Synthetic delivery details/ }).click();
	await startedPromise;
	await page.getByRole("button", { name: /Plain text fixture/ }).click();
	await page.getByText("Only plain text is available.").waitFor();
	release();
	await page.waitForTimeout(250);
	check((await page.locator('iframe[title="Email preview"]').count()) === 0 && (await page.getByText("Some embedded images could not be displayed.").count()) === 0, "A stale image request changed another message.");
	await page.unrouteAll();
	let releaseTimeout;
	let timeoutStarted;
	const timeoutStartedPromise = new Promise((resolve) => { timeoutStarted = resolve; });
	const timeoutHeld = new Promise((resolve) => { releaseTimeout = resolve; });
	await page.route((url) => url.origin === current.origin && url.pathname.includes("/messages/") && url.pathname.includes("/part/"), async (route) => {
		timeoutStarted();
		await timeoutHeld;
		try { await route.continue(); } catch { /* The preview may have cancelled the request. */ }
	});
	await page.getByRole("button", { name: /Synthetic delivery details/ }).click();
	await timeoutStartedPromise;
	await page.getByText("Loading embedded images…").waitFor();
	await page.getByText("Some embedded images could not be displayed.").waitFor({ timeout: 13000 });
	check((await page.frameLocator('iframe[title="Email preview"]').locator('img[alt="Logo"]').getAttribute("src")) === null, "A timed-out image was rendered.");
	releaseTimeout();
	await page.waitForTimeout(250);
	check((await page.frameLocator('iframe[title="Email preview"]').locator('img[alt="Logo"]').getAttribute("src")) === null, "A late image response changed the preview.");
	return { result: "PASS", checks: ["CID image", "encoded and duplicate IDs", "unsafe and oversized parts", "scoped requests", "sandbox", "original source", "denied image", "stale request", "timeout"] };
}
