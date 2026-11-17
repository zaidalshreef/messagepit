/* Run only against a disposable open workspace on 127.0.0.1:18765. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = "http://127.0.0.1:18765";
	check(new URL(page.url()).origin === origin, "Use only the disposable template workspace.");
	const api = async (method, path, data) => {
		const response = await page.request.fetch(origin + path, { method, data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic ${method} failed with ${response.status()}.`);
		const body = await response.text();
		return body ? JSON.parse(body) : null;
	};
	const group = await api("POST", "/api/v1/groups", { name: "Open copy fixture" });
	const project = await api("POST", `/api/v1/groups/${group.id}/projects`, { name: "Open copy project" });
	const environment = (await api("GET", `/api/v1/projects/${project.id}/environments`)).environments[0].id;
	const endpoint = `/api/v1/environments/${environment}/email-templates`;
	const original = (await api("POST", endpoint, { name: "Open source", reference: "open-source", kind: "Standard", layout_id: "", subject: "Open subject", text: "Open content", html: "" })).template;
	await page.goto(origin + `/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(environment)}`);
	await page.getByRole("button", { name: "Email templates", exact: true }).click();
	const panel = page.locator('section[aria-labelledby="email-templates-title"]');
	await panel.getByRole("button", { name: /^Open source/ }).click();
	await panel.getByRole("button", { name: "Duplicate as draft" }).click();
	await panel.getByText("Draft copied. Enter a new name before saving.").waitFor();
	check(await panel.getByLabel("Application reference (optional)").inputValue() === "", "The source reference was copied.");
	await panel.getByLabel("Template name").fill("Open copy");
	await panel.getByRole("button", { name: "Save template", exact: true }).click();
	await panel.getByText("Template saved. Use its ID or application reference in your test application.").waitFor();
	const items = (await api("GET", endpoint)).templates;
	const copy = items.find((item) => item.name === "Open copy");
	check(items.length === 2 && copy?.id !== original.id && copy.text === "Open content", "Open workspace did not save an independent copy.");
	return { result: "PASS", checks: ["open workspace", "independent copy", "reference cleared"] };
}
