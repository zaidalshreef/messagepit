/* Run against a fresh, seeded synthetic open workspace on loopback. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url());
	check(origin.hostname === "127.0.0.1", "This test requires a loopback application.");
	page.setDefaultTimeout(5000);
	let trackerRequests = 0;
	page.on("request", (request) => { if (request.url().includes("synthetic-tracker")) trackerRequests++; });
	await page.goto(origin.origin + "/projects");
	await page.getByRole("button", { name: /Synthetic address inspection/ }).click();
	const detail = page.locator("#project-capture-detail");
	await detail.getByRole("heading", { name: "Synthetic address inspection" }).waitFor();
	await detail.getByRole("button", { name: "View addresses", exact: true }).click();
	const addresses = detail.getByRole("region", { name: "Web addresses" });
	await addresses.getByRole("heading", { name: "Web addresses" }).waitFor();
	for (const value of ["https://example.test/welcome?token=synthetic", "https://example.test/style.css", "http://127.0.0.1:18997/synthetic-tracker", "https://example.test/text?token=synthetic", "https://مثال.إختبار/تأكيد"]) {
		check(await addresses.getByText(value, { exact: true }).isVisible(), "A synthetic address is missing.");
	}
	check((await addresses.locator("a, img, script").count()) === 0, "Address output became active markup.");
	const filter = addresses.getByRole("searchbox", { name: "Filter addresses" });
	await filter.fill("welcome");
	check(await addresses.getByText("https://example.test/welcome?token=synthetic", { exact: true }).isVisible(), "Filter did not find the address.");
	check((await addresses.getByText("https://example.test/style.css", { exact: true }).count()) === 0, "Filter did not narrow the addresses.");
	await filter.fill("no-such-address");
	check(await addresses.getByText("No matching addresses.").isVisible(), "Filter empty state is missing.");
	await detail.getByRole("button", { name: "Hide addresses", exact: true }).click();
	await page.getByRole("button", { name: /Synthetic message without addresses/ }).click();
	await detail.getByRole("heading", { name: "Synthetic message without addresses" }).waitFor();
	await detail.getByRole("button", { name: "View addresses", exact: true }).click();
	await addresses.getByText("No web addresses found in the scanned content.").waitFor();
	await detail.getByRole("button", { name: "Hide addresses", exact: true }).click();
	await page.route("**/links", (route) => route.fulfill({ json: { links: ["<img src=x onerror=window.syntheticAddressExecuted=true>"], truncated: true } }));
	await detail.getByRole("button", { name: "View addresses", exact: true }).click();
	await addresses.getByText("Some sources were skipped or the address limit was reached. Download the raw email for the complete content.").waitFor();
	check((await addresses.locator("img, script, a").count()) === 0 && !(await page.evaluate(() => window.syntheticAddressExecuted)), "Hostile address output became executable.");
	await detail.getByRole("button", { name: "Hide addresses", exact: true }).click();
	await page.unroute("**/links");
	await page.getByRole("button", { name: /Synthetic address inspection/ }).click();
	await detail.getByRole("heading", { name: "Synthetic address inspection" }).waitFor();
	await detail.getByRole("button", { name: "View addresses", exact: true }).click();
	await addresses.getByRole("heading", { name: "Web addresses" }).waitFor();
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark" });
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
	check(layout.scroll <= layout.width && layout.dir === "rtl" && layout.theme === "dark", "Mobile Arabic dark layout failed.");
	check(await detail.getByRole("heading", { name: "عناوين الويب" }).isVisible(), "Address heading was not localized.");
	const direction = await detail.locator(".devlab-email-addresses code").first().evaluate((element) => ({ direction: getComputedStyle(element).direction, align: getComputedStyle(element).textAlign, display: getComputedStyle(element).display }));
	check(direction.direction === "ltr" && ["start", "left"].includes(direction.align) && direction.display === "block", "Addresses did not retain readable left-to-right alignment.");
	check(trackerRequests === 0, "The browser requested the synthetic tracker.");
	return { result: "PASS", checks: ["addresses and filtering", "empty state", "truncation", "safe output", "no browser tracker request", "mobile RTL dark"] };
}
