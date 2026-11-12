import "rapidoc";

const colors = {
	light: {
		"bg-color": "#ffffff",
		"text-color": "#212529",
		"nav-bg-color": "#e3e8ec",
		"nav-text-color": "#212529",
		"nav-hover-bg-color": "#ffffff",
		"nav-hover-text-color": "#212529",
		"header-color": "#2c3e50",
		"primary-color": "#2c3e50",
	},
	dark: {
		"bg-color": "#17131c",
		"text-color": "#f3f3f3",
		"nav-bg-color": "#241e2b",
		"nav-text-color": "#f3f3f3",
		"nav-hover-bg-color": "#383041",
		"nav-hover-text-color": "#f3f3f3",
		"header-color": "#241e2b",
		"primary-color": "#ede1f6",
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
