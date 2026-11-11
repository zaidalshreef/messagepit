<script setup>
import axios from "axios";
import { ref, watch } from "vue";
import { useCommon } from "../composables/useCommon";
import { setOTPNotificationPreference } from "../pwa";

const props = defineProps({ environment: { type: Object, required: true } });
const { resolve } = useCommon();
const configured = ref(false);
const enabled = ref(false);
const publicKey = ref("");
const loading = ref(true);
const pending = ref(false);
const message = ref("");
const supported =
	window.isSecureContext && "serviceWorker" in navigator && "PushManager" in window && "Notification" in window;
let requestVersion = 0;

function path(id) {
	return resolve(`/api/v1/environments/${encodeURIComponent(id)}/otp-notifications`);
}

function keyBytes(value) {
	const raw = atob(
		value
			.replace(/-/g, "+")
			.replace(/_/g, "/")
			.padEnd(Math.ceil(value.length / 4) * 4, "="),
	);
	return Uint8Array.from(raw, (character) => character.charCodeAt(0));
}

async function registration() {
	return Promise.race([
		navigator.serviceWorker.ready,
		new Promise((_, reject) =>
			window.setTimeout(() => reject(new Error("Notification service unavailable")), 8000),
		),
	]);
}

async function load() {
	const version = ++requestVersion;
	loading.value = true;
	message.value = "";
	configured.value = false;
	enabled.value = false;
	publicKey.value = "";
	try {
		const response = await axios.get(path(props.environment.id));
		if (version !== requestVersion) return;
		configured.value = response.data.configured;
		enabled.value = response.data.enabled;
		publicKey.value = response.data.public_key || "";
		if (enabled.value && supported) {
			const worker = await registration();
			const subscription = await worker.pushManager.getSubscription();
			if (version === requestVersion && (!subscription || Notification.permission !== "granted")) {
				message.value = "This device is no longer subscribed. Disable alerts here, then enable them again.";
			}
		}
	} catch {
		if (version === requestVersion) message.value = "Unable to load notification settings. Refresh and try again.";
	} finally {
		if (version === requestVersion) loading.value = false;
	}
}

async function enable() {
	if (!supported || pending.value) return;
	const environment = props.environment.id;
	pending.value = true;
	message.value = "";
	let worker;
	try {
		// Permission is requested directly from the user's button press.
		if ((await Notification.requestPermission()) !== "granted") {
			throw new Error("Allow notifications in your browser or device settings to continue.");
		}
		worker = await registration();
		const desiredKey = keyBytes(publicKey.value);
		let subscription = await worker.pushManager.getSubscription();
		if (subscription) {
			const currentKey = subscription.options?.applicationServerKey;
			const current = currentKey ? new Uint8Array(currentKey) : [];
			if (current.length !== desiredKey.length || current.some((value, index) => value !== desiredKey[index])) {
				await subscription.unsubscribe();
				subscription = null;
			}
		}
		if (!subscription) {
			subscription = await worker.pushManager.subscribe({
				userVisibleOnly: true,
				applicationServerKey: desiredKey,
			});
		}
		if (props.environment.id !== environment)
			throw new Error("Environment changed. Select it again to enable alerts.");
		const activation = Array.from(crypto.getRandomValues(new Uint8Array(16)), (value) =>
			value.toString(16).padStart(2, "0"),
		).join("");
		await setOTPNotificationPreference(worker, true, environment, activation);
		const data = subscription.toJSON();
		await axios.post(path(environment), { subscription: { endpoint: data.endpoint, keys: data.keys }, activation });
		if (props.environment.id !== environment) {
			await axios.delete(path(environment));
			throw new Error("Environment changed. Select it again to enable alerts.");
		}
		enabled.value = true;
		message.value = "OTP notifications are enabled for this environment and session.";
	} catch (error) {
		if (worker) await setOTPNotificationPreference(worker, false).catch(() => {});
		message.value =
			error.message?.startsWith("Allow notifications") || error.message?.startsWith("Environment changed")
				? error.message
				: "Unable to enable notifications. Check device permission and try again.";
	} finally {
		pending.value = false;
	}
}

async function disable() {
	if (!supported || pending.value) return;
	const environment = props.environment.id;
	pending.value = true;
	message.value = "";
	try {
		const worker = await registration();
		await setOTPNotificationPreference(worker, false);
		const subscription = await worker.pushManager.getSubscription();
		if (subscription) await subscription.unsubscribe();
		for (const notification of await worker.getNotifications({ tag: "mim-devlab-otp" })) notification.close();
		enabled.value = false;
		await axios.delete(path(environment));
		message.value = "OTP notifications are off on this device.";
	} catch {
		message.value = "Unable to finish disabling notifications. Check your connection and device settings.";
	} finally {
		pending.value = false;
	}
}

watch(() => props.environment.id, load, { immediate: true });
</script>

<template>
	<details class="devlab-otp-notifications mb-3">
		<summary>
			OTP notifications <span class="text-muted">{{ enabled ? "· On" : "· Off" }}</span>
		</summary>
		<div class="pt-2">
			<p class="small text-muted mb-2">
				Receive codes from captured email and SMS in this environment, including while the app is closed. Your
				browser's push service delivers the encrypted alert; codes may appear on your lock screen. Enabling a
				different environment replaces this one.
			</p>
			<p v-if="!supported" class="small text-muted mb-2">
				Notifications require a secure connection and a supported browser. On iPhone or iPad, add the app to
				your Home Screen first.
			</p>
			<p v-else-if="!loading && !configured" class="small text-muted mb-2">
				Background notifications are not configured. Contact your administrator.
			</p>
			<template v-else-if="!loading">
				<button v-if="!enabled" class="btn btn-sm btn-outline-primary" :disabled="pending" @click="enable">
					Enable OTP notifications
				</button>
				<button v-else class="btn btn-sm btn-outline-secondary" :disabled="pending" @click="disable">
					Disable OTP notifications
				</button>
				<p class="small text-muted mt-2 mb-0">
					Alerts are best effort. New sends stop at sign-out, session expiry, or server restart; an alert
					already queued may arrive briefly afterward. Manage device permission in system settings.
				</p>
			</template>
			<p v-if="message" class="small mt-2 mb-0" role="status">{{ message }}</p>
		</div>
	</details>
</template>
