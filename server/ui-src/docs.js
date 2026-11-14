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
		"bg-color": "#1a1a1a",
		"text-color": "#e6e6e6",
		"nav-bg-color": "#242725",
		"nav-text-color": "#e6e6e6",
		"nav-hover-bg-color": "#293d39",
		"nav-hover-text-color": "#e6e6e6",
		"header-color": "#242725",
		"primary-color": "#66d6c7",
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
