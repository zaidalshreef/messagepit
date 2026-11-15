import { ref } from "vue";

export const signOutPending = ref(false);
export const signedOut = ref(false);
export const signOutUnknown = ref(false);

let signOutUnload = false;
const allowedUnloadEvents = new WeakSet();

export function resetSignOutUnload() {
	signOutUnload = false;
}

export function allowSignOutUnload() {
	signOutUnload = true;
}

export function suppressSignOutUnload(event) {
	if (allowedUnloadEvents.has(event)) return true;
	if (!signOutUnload) return false;
	allowedUnloadEvents.add(event);
	resetSignOutUnload();
	return true;
}

window.addEventListener("pointerdown", resetSignOutUnload);
window.addEventListener("keydown", resetSignOutUnload);
