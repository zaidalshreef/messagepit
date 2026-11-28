(() => {
	const storageKey = "theme";
	const system = typeof window.matchMedia === "function" ? window.matchMedia("(prefers-color-scheme: dark)") : null;
	const normalize = (value) => (value === "light" || value === "dark" ? value : "auto");
	let preference = "auto";
	let resolved = "light";
	try {
		preference = normalize(window.localStorage.getItem(storageKey));
	} catch {
		// The appearance still works for this page when storage is unavailable.
	}

	function apply() {
		resolved = preference === "auto" ? (system?.matches ? "dark" : "light") : preference;
		document.documentElement.setAttribute("data-bs-theme", resolved);
		document.documentElement.classList.toggle("dark", resolved === "dark");
		document.documentElement.style.colorScheme = resolved;
		document
			.querySelector('meta[name="theme-color"]')
			?.setAttribute("content", resolved === "dark" ? "#111827" : "#f9fafb");
		document.querySelectorAll("[data-devlab-theme-select]").forEach((select) => {
			select.value = preference;
		});
		window.dispatchEvent(new CustomEvent("devlab-theme-change", { detail: { preference, resolved } }));
	}

	function set(value) {
		if (value !== "auto" && value !== "light" && value !== "dark") return;
		preference = value;
		try {
			if (value === "auto") window.localStorage.removeItem(storageKey);
			else window.localStorage.setItem(storageKey, value);
		} catch {
			// The chosen appearance remains active until the page is closed.
		}
		apply();
	}

	window.MIMDevLabTheme = Object.freeze({
		get preference() {
			return preference;
		},
		get resolved() {
			return resolved;
		},
		set,
	});
	const systemChanged = () => {
		if (preference === "auto") apply();
	};
	if (system?.addEventListener) system.addEventListener("change", systemChanged);
	else system?.addListener(systemChanged);
	window.addEventListener("storage", (event) => {
		if (event.key === storageKey || event.key === null) {
			preference = normalize(event.newValue);
			apply();
		}
	});
	document.addEventListener("DOMContentLoaded", apply);
	document.addEventListener("change", (event) => {
		if (event.target?.matches?.("[data-devlab-theme-select]")) set(event.target.value);
	});
	apply();
})();
