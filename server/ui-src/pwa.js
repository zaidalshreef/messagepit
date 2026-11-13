export function registerPWA() {
	if (!window.isSecureContext || !("serviceWorker" in navigator)) return;
	const webroot = document.getElementById("app")?.dataset.webroot || "/";
	navigator.serviceWorker.register(`${webroot}service-worker.js`, { scope: webroot }).catch((error) => {
		console.warn("MIM DevLab offline support is unavailable", error);
	});
}

// Tabs share one device subscription, so only one may change it at a time.
export async function withOTPNotificationLock(action) {
	if (typeof navigator.locks?.request !== "function") {
		await action();
		return true;
	}
	const webroot = document.getElementById("app")?.dataset.webroot || "/";
	return navigator.locks.request(`mim-devlab-otp:${webroot}`, { ifAvailable: true }, async (lock) => {
		if (!lock) return false;
		await action();
		return true;
	});
}

// Store the chosen environment and enabled flag, never the captured OTP.
export function setOTPNotificationPreference(registration, enabled, environment = "", activation = "") {
	return new Promise((resolve, reject) => {
		if (!registration.active) {
			reject(new Error("Notification service is unavailable"));
			return;
		}
		const channel = new MessageChannel();
		const timeout = window.setTimeout(() => {
			channel.port1.close();
			reject(new Error("Notification service did not respond"));
		}, 5000);
		channel.port1.onmessage = (event) => {
			window.clearTimeout(timeout);
			channel.port1.close();
			if (event.data?.ok) resolve();
			else reject(new Error("Unable to update notification settings"));
		};
		registration.active.postMessage({ type: "otp-notifications", enabled, environment, activation }, [
			channel.port2,
		]);
	});
}
