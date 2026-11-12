import { ref } from "vue";

const controller = window.MIMDevLabTheme;
export const themePreference = ref(controller?.preference ?? "auto");
export const resolvedTheme = ref(controller?.resolved ?? "light");

window.addEventListener("devlab-theme-change", (event) => {
	themePreference.value = event.detail.preference;
	resolvedTheme.value = event.detail.resolved;
});

export function setThemePreference(value) {
	controller?.set(value);
}
