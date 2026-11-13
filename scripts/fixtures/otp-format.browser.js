/* Run against an isolated open workspace seeded with otp-format-seed.py. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url());
	check(origin.hostname === "127.0.0.1", "This test requires a loopback application.");
	await page.setViewportSize({ width: 390, height: 844 });
	await page.goto(origin.origin + "/projects");
	const english = page.getByRole("button", { name: "Switch to English" });
	if (await english.isVisible()) await english.click();
	const detail = page.locator("#project-capture-detail");
	const findCode = async () => {
		const result = page.waitForResponse((response) => new URL(response.url()).pathname.endsWith("/otp"));
		await detail.getByRole("button", { name: "Find verification code" }).click();
		return result;
	};
	const open = async (name) => {
		if (await detail.isVisible()) await detail.getByRole("button", { name: "Back to captures" }).click();
		await page.getByRole("button", { name }).click();
	};
	await open(/Synthetic verification format email/);
	let response = await findCode();
	check(response.status() === 422 && (await response.text()) === "Unsupported verification code format\n", "Email format returned the wrong result.");
	await detail.getByText("This verification code uses an unsupported format. Check the message for the full code.").waitFor();
	await detail.getByRole("button", { name: "Back to captures" }).click();
	await page.getByRole("button", { name: "SMS", exact: true }).click();
	for (const name of [/1234-5678/, /ABC-1234/, /١٢٣٤\u200f٥٦٧٨/]) {
		await open(name);
		response = await findCode();
		check(response.status() === 422 && (await response.text()) === "Unsupported verification code format\n", "SMS format returned the wrong result.");
		check(response.headers()["cache-control"] === "no-store", "Verification result may be cached.");
		await detail.getByText("This verification code uses an unsupported format. Check the message for the full code.").waitFor();
		check((await detail.getByText("Verification code:", { exact: true }).count()) === 0, "A partial code appeared in the inbox.");
	}
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	await detail.getByText("صيغة رمز التحقق غير مدعومة. راجع الرسالة للاطلاع على الرمز الكامل.").waitFor();
	await page.getByRole("button", { name: "Switch to English" }).click();
	await open(/१२३४५६/);
	response = await findCode();
	check(response.status() === 422 && (await response.text()) === "Unsupported verification code digits\n", "The existing unsupported-digit response changed.");
	await detail.getByText("This verification code uses unsupported digits.").waitFor();
	await open(/004201 expires/);
	response = await findCode();
	check(response.status() === 200 && (await response.json()).code === "004201", "A valid verification code stopped working.");
	await detail.getByText("004201", { exact: true }).waitFor();
	check((await detail.getByText("This verification code uses unsupported digits.").count()) === 0, "An error remained after selecting a valid code.");
	return { result: "PASS", checks: ["email format", "SMS formats", "Arabic message", "existing digit response", "valid code and recovery"] };
}
