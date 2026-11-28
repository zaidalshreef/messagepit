import "rapidoc";

const colors = {
	light: {
		"bg-color": "#f9fafb",
		"text-color": "#111827",
		"nav-bg-color": "#f3f4f6",
		"nav-text-color": "#111827",
		"nav-hover-bg-color": "#ffffff",
		"nav-hover-text-color": "#0f766e",
		"header-color": "#111827",
		"primary-color": "#0f766e",
	},
	dark: {
		"bg-color": "#111827",
		"text-color": "#f3f4f6",
		"nav-bg-color": "#0c111b",
		"nav-text-color": "#e5e7eb",
		"nav-hover-bg-color": "#1f2937",
		"nav-hover-text-color": "#ffffff",
		"header-color": "#0c111b",
		"primary-color": "#1ad9c7",
	},
};

function applyAppearance() {
	const documentation = document.getElementById("thedoc");
	if (!documentation) return;
	const theme = window.MIMDevLabTheme?.resolved === "dark" ? "dark" : "light";
	for (const [attribute, value] of Object.entries(colors[theme])) documentation.setAttribute(attribute, value);
	documentation.setAttribute("theme", theme);
}

document.addEventListener("DOMContentLoaded", applyAppearance);
window.addEventListener("devlab-theme-change", applyAppearance);
