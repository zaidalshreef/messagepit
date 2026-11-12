/* Run against isolated standalone (8041/1843) or open-workspace (8042/1844) instances. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const current = new URL(page.url());
	check(current.hostname === "127.0.0.1" && ["8041", "8042"].includes(current.port), "This test requires an isolated loopback instance.");
	const open = current.port === "8042";
	const capturePort = open ? 1844 : 1843;
	const bytes = Buffer.from([255, 0, 128, 60, 115, 99, 114, 105, 112, 116, 62, 254]);
	const capture = await page.request.post(`http://127.0.0.1:${capturePort}/binary/standalone`, { data: bytes, headers: { "Content-Type": "text/html" } });
	check(capture.status() === 200, "Synthetic standalone capture failed.");
	let downloadLink;
	if (open) {
		await page.goto(current.origin + "/projects");
		await page.getByRole("button", { name: "Webhooks", exact: true }).click();
		const row = page.getByRole("button", { name: /POST \/binary\/standalone/ });
		check((await row.innerText()).includes("Preview unavailable"), "Open workspace displayed an invalid snippet.");
		await row.click();
		const detail = page.locator("#project-capture-detail");
		await detail.getByText("This body contains bytes that cannot be displayed as text.", { exact: true }).waitFor();
		downloadLink = detail.getByRole("link", { name: "Download body", exact: true });
	} else {
		const list = await (await page.request.get(current.origin + "/api/v1/webhooks")).json();
		const item = list.messages.find((record) => record.Path === "/binary/standalone");
		check(item && item.SnippetIsUTF8 === false, "Standalone list misreported the binary snippet.");
		await page.goto(current.origin + `/webhooks/view/${item.ID}`);
		await page.getByText("This body contains bytes that cannot be displayed as text.", { exact: true }).waitFor();
		downloadLink = page.getByRole("link", { name: "Download body", exact: true });
	}
	const pendingDownload = page.waitForEvent("download");
	await downloadLink.click();
	const download = await pendingDownload;
	const chunks = [];
	for await (const chunk of await download.createReadStream()) chunks.push(chunk);
	check(Buffer.concat(chunks).equals(bytes), "Standalone download changed the original bytes.");
	if (!open) {
		const sent = [];
		await page.route(current.origin + "/__synthetic_replay", async (route) => {
			sent.push(route.request().postDataBuffer());
			await route.fulfill({ status: 200, body: "ok" });
		});
		await page.getByPlaceholder("https://your-service/webhook").fill(current.origin + "/__synthetic_replay");
		await page.getByRole("button", { name: /Replay/ }).click();
		await page.locator(".text-success").filter({ hasText: "200" }).waitFor({ timeout: 5000 });
		check(sent.length === 1 && sent[0]?.equals(bytes), "Standalone replay changed the original bytes.");
	}
	return { result: "PASS", mode: open ? "open workspace" : "standalone", checks: ["binary capture", "safe preview", "original-byte download", ...(open ? [] : ["binary replay"])] };
}
