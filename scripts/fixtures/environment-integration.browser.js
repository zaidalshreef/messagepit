/* Run against a disposable, seeded open workspace on 127.0.0.1:8044. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	check(new URL(page.url()).origin === "http://127.0.0.1:8044", "Use only the disposable workspace.");
	await page.goto("http://127.0.0.1:8044/projects");
	await page.getByRole("button", { name: /Synthetic address inspection/ }).click();
	const detail = page.locator("#project-capture-detail");
	await detail.getByRole("heading", { name: "Synthetic address inspection" }).waitFor();
	const workspace = page.getByRole("group", { name: "Environment workspace" });
	await workspace.getByRole("button", { name: "API mocks" }).click();
	await page.getByRole("link", { name: "Connection details", exact: true }).click();
	await page.locator("#integration[open]").waitFor();
	check(await page.getByText("This workspace accepts captures and API requests without credentials.").isVisible(), "Open-workspace setup is missing.");
	check(await page.getByText("X-DevLab-Environment", { exact: true }).isVisible(), "Environment capture instruction is missing.");
	const environment = new URL(page.url()).searchParams.get("environment");
	check((await page.locator(".devlab-connection-guide").getByLabel("Environment ID", { exact: true }).inputValue()) === environment, "The guide does not match the selected environment.");
	check(new URL(page.url()).pathname === "/settings/projects", "Connection guidance is not in settings.");
	return { result: "PASS", checks: ["environment integration", "open workspace instructions", "settings navigation"] };
}
