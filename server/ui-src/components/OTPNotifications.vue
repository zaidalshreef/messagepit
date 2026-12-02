<script setup>
import axios from "axios";
import { onBeforeUnmount, onMounted, ref, watch } from "vue";
import { Button } from "@/components/ui/button";
import { useCommon } from "../composables/useCommon";
import { setOTPNotificationPreference, withOTPNotificationLock } from "../pwa";
import { t } from "../stores/locale";

const props = defineProps({
	environment: { type: Object, required: true },
	placement: { type: String, default: "inbox" },
});
const { resolve } = useCommon();
const configured = ref(false);
const enabled = ref(false);
const publicKey = ref("");
const loading = ref(true);
const statusKnown = ref(false);
const pending = ref(false);
const message = ref("");
const supported =
	window.isSecureContext && "serviceWorker" in navigator && "PushManager" in window && "Notification" in window;
const lockAvailable = typeof navigator.locks?.request === "function";
let requestVersion = 0;
let disposed = false;
let refreshPending = false;
let statusChannel = null;
const repairEnvironments = new Set();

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

function announceStatusChange() {
	try {
		statusChannel?.postMessage("changed");
	} catch {
		// A closed channel does not change the result of the server request.
	}
}

function refreshFromPeer() {
	if (pending.value) refreshPending = true;
	else load();
}

function refreshWhenVisible() {
	if (!pending.value && document.visibilityState === "visible") load();
}

function finishOperation(version) {
	pending.value = false;
	if (!disposed && (version !== requestVersion || refreshPending)) {
		refreshPending = false;
		load();
	}
}

async function load() {
	const version = ++requestVersion;
	loading.value = true;
	statusKnown.value = false;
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
		statusKnown.value = true;
		if (!enabled.value) repairEnvironments.delete(props.environment.id);
		if (enabled.value && repairEnvironments.has(props.environment.id)) {
			message.value =
				"Device notification settings may be out of sync. Disable alerts here, then enable them again.";
		} else if (enabled.value && supported) {
			try {
				const worker = await registration();
				const subscription = await worker.pushManager.getSubscription();
				if (version === requestVersion && (!subscription || Notification.permission !== "granted")) {
					message.value = "This device is no longer subscribed. Disable alerts here, then enable them again.";
				}
			} catch {
				if (version === requestVersion)
					message.value =
						"Unable to check this device's subscription. Disable alerts here, then enable them again.";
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
	const version = requestVersion;
	const key = publicKey.value;
	pending.value = true;
	message.value = "";
	try {
		// Permission is requested directly from the user's button press.
		if ((await Notification.requestPermission()) !== "granted") {
			throw new Error("Allow notifications in your browser or device settings to continue.");
		}
		const acquired = await withOTPNotificationLock(async () => {
			let worker;
			let preferenceAttempted = false;
			let serverMayBeEnabled = false;
			try {
				if (version !== requestVersion || props.environment.id !== environment)
					throw new Error("Environment changed. Select it again to enable alerts.");
				worker = await registration();
				if (version !== requestVersion || props.environment.id !== environment)
					throw new Error("Environment changed. Select it again to enable alerts.");
				const desiredKey = keyBytes(key);
				let subscription = await worker.pushManager.getSubscription();
				if (version !== requestVersion || props.environment.id !== environment)
					throw new Error("Environment changed. Select it again to enable alerts.");
				if (subscription) {
					const currentKey = subscription.options?.applicationServerKey;
					const current = currentKey ? new Uint8Array(currentKey) : [];
					if (
						current.length !== desiredKey.length ||
						current.some((value, index) => value !== desiredKey[index])
					) {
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
				if (version !== requestVersion || props.environment.id !== environment)
					throw new Error("Environment changed. Select it again to enable alerts.");
				const activation = Array.from(crypto.getRandomValues(new Uint8Array(16)), (value) =>
					value.toString(16).padStart(2, "0"),
				).join("");
				preferenceAttempted = true;
				await setOTPNotificationPreference(worker, true, environment, activation);
				if (version !== requestVersion || props.environment.id !== environment)
					throw new Error("Environment changed. Select it again to enable alerts.");
				const data = subscription.toJSON();
				serverMayBeEnabled = true;
				await axios.post(
					path(environment),
					{ subscription: { endpoint: data.endpoint, keys: data.keys }, activation },
					{ timeout: 10000 },
				);
				announceStatusChange();
				if (version !== requestVersion || props.environment.id !== environment) {
					await axios.delete(path(environment), { timeout: 10000 });
					serverMayBeEnabled = false;
					announceStatusChange();
					throw new Error("Environment changed. Select it again to enable alerts.");
				}
				enabled.value = true;
				repairEnvironments.delete(environment);
				message.value = "OTP notifications are enabled for this environment and session.";
			} catch (error) {
				if (worker && preferenceAttempted) await setOTPNotificationPreference(worker, false).catch(() => {});
				if (serverMayBeEnabled) {
					repairEnvironments.add(environment);
					await axios.delete(path(environment), { timeout: 10000 }).catch(() => {});
					announceStatusChange();
				}
				throw error;
			}
		});
		if (!acquired && version === requestVersion && props.environment.id === environment)
			message.value = "Notifications are being updated in another tab. Try again.";
	} catch (error) {
		if (version === requestVersion && props.environment.id === environment) {
			if (repairEnvironments.has(environment)) {
				statusKnown.value = false;
				message.value = "Could not confirm whether alerts were enabled. Check your connection and try again.";
			} else {
				message.value =
					error.message?.startsWith("Allow notifications") || error.message?.startsWith("Environment changed")
						? error.message
						: "Unable to enable notifications. Check device permission and try again.";
			}
		}
	} finally {
		finishOperation(version);
	}
}

async function clearDeviceAlerts() {
	if (!window.isSecureContext || !("serviceWorker" in navigator)) return false;
	let worker;
	try {
		worker = await registration();
	} catch {
		return false;
	}
	const results = await Promise.allSettled([
		setOTPNotificationPreference(worker, false),
		(async () => {
			if (!worker.pushManager) throw new Error("Push manager unavailable");
			const subscription = await worker.pushManager.getSubscription();
			if (subscription && !(await subscription.unsubscribe())) throw new Error("Unable to unsubscribe");
		})(),
		(async () => {
			if (typeof worker.getNotifications !== "function") throw new Error("Notifications unavailable");
			for (const notification of await worker.getNotifications({ tag: "mim-devlab-otp" })) notification.close();
		})(),
	]);
	return results.every((result) => result.status === "fulfilled");
}

async function disable() {
	if (pending.value) return;
	const environment = props.environment.id;
	const version = requestVersion;
	pending.value = true;
	message.value = "";
	try {
		const acquired = await withOTPNotificationLock(async () => {
			if (version !== requestVersion || props.environment.id !== environment) return;
			const current = await axios.get(path(environment), { timeout: 10000 });
			if (version !== requestVersion || props.environment.id !== environment) return;
			if (!current.data.enabled) {
				enabled.value = false;
				message.value = "Notification settings changed in another tab. Check the selected environment.";
				return;
			}
			const [server, device] = await Promise.allSettled([
				axios.delete(path(environment), { timeout: 10000 }).then((response) => {
					announceStatusChange();
					return response;
				}),
				clearDeviceAlerts(),
			]);
			if (version !== requestVersion || props.environment.id !== environment) return;
			if (server.status === "fulfilled") {
				enabled.value = false;
				repairEnvironments.delete(environment);
				message.value =
					device.status === "fulfilled" && device.value
						? "OTP notifications are off on this device."
						: "Server alerts are off. Check device settings for any remaining alerts.";
			} else {
				message.value = "Could not turn off server alerts. Check your connection and try again.";
			}
		});
		if (!acquired && version === requestVersion && props.environment.id === environment)
			message.value = "Notifications are being updated in another tab. Try again.";
	} catch {
		if (version === requestVersion && props.environment.id === environment)
			message.value = "Unable to check current notification settings. Check your connection and try again.";
	} finally {
		finishOperation(version);
	}
}

watch(() => props.environment.id, load, { immediate: true });
onMounted(() => {
	try {
		if ("BroadcastChannel" in window) {
			statusChannel = new BroadcastChannel(`mim-devlab-otp:${resolve("/")}`);
			statusChannel.onmessage = (event) => {
				if (event.data === "changed") refreshFromPeer();
			};
		}
	} catch {
		// Rechecking on focus remains available if cross-tab messaging is blocked.
	}
	window.addEventListener("focus", refreshWhenVisible);
	document.addEventListener("visibilitychange", refreshWhenVisible);
});
onBeforeUnmount(() => {
	disposed = true;
	requestVersion++;
	window.removeEventListener("focus", refreshWhenVisible);
	document.removeEventListener("visibilitychange", refreshWhenVisible);
	statusChannel?.close();
});
</script>

<template>
	<details
		class="devlab-otp-notifications mb-0"
		:open="props.placement === 'settings' ? true : undefined"
		:data-otp-placement="props.placement"
	>
		<summary>
			{{ t("OTP notifications") }}
			<span class="text-muted-foreground" role="status"
				>· {{ t(loading ? "Checking…" : !statusKnown ? "Status unavailable" : enabled ? "On" : "Off") }}</span
			>
		</summary>
		<div class="pt-2">
			<p class="text-sm text-muted-foreground mb-2">
				{{
					t(
						"Receive codes from captured email and SMS in this environment, including while the app is closed. Your browser's push service delivers the encrypted alert; codes may appear on your lock screen. Enabling a different environment replaces this one.",
					)
				}}
			</p>
			<p v-if="!supported" class="text-sm text-muted-foreground mb-2">
				{{
					t(
						"Notifications require a secure connection and a supported browser. On iPhone or iPad, add the app to your Home Screen first.",
					)
				}}
			</p>
			<p v-if="supported && !lockAvailable" class="text-sm text-muted-foreground mb-2">
				{{ t("This browser cannot coordinate notification changes between tabs. Use one tab at a time.") }}
			</p>
			<p v-if="!loading && statusKnown && !configured && !enabled" class="text-sm text-muted-foreground mb-2">
				{{ t("Background notifications are not configured. Contact your administrator.") }}
			</p>
			<Button
				v-if="!loading && statusKnown && enabled"
				type="button"
				variant="outline"
				size="sm"
				:disabled="pending"
				@click="disable"
			>
				{{ t("Disable OTP notifications") }}
			</Button>
			<Button
				v-else-if="!loading && statusKnown && configured && supported"
				type="button"
				size="sm"
				:disabled="pending"
				@click="enable"
			>
				{{ t("Enable OTP notifications") }}
			</Button>
			<Button
				v-else-if="!loading && !statusKnown"
				type="button"
				variant="outline"
				size="sm"
				:disabled="pending"
				@click="load"
			>
				{{ t("Try again") }}
			</Button>
			<template v-if="!loading && statusKnown && configured">
				<p class="text-sm text-muted-foreground mt-2 mb-0">
					{{
						t(
							"Alerts are best effort. New sends stop at sign-out, session expiry, or server restart; an alert already queued may arrive briefly afterward. Manage device permission in system settings.",
						)
					}}
				</p>
			</template>
			<p v-if="message" class="text-sm mt-2 mb-0" role="status">{{ t(message) }}</p>
		</div>
	</details>
</template>
