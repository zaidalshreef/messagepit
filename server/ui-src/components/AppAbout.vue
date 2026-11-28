<script setup>
import AjaxLoader from "./AjaxLoader.vue";
import Settings from "./AppSettings.vue";
import { Button, buttonVariants } from "@/components/ui/button";
import { computed } from "vue";
import { mailbox } from "../stores/mailbox";
import { useCommon } from "../composables/useCommon";
import { setOTPNotificationPreference } from "../pwa";
import { resolvedTheme, setThemePreference, themePreference } from "../stores/theme";
import { locale, setLocale, t } from "../stores/locale";
import { allowSignOutUnload, resetSignOutUnload, signedOut, signOutPending, signOutUnknown } from "../stores/session";

const { loading, get, resolve, getFileSize, secondsToRelative, modal } = useCommon();
const localAuthEnabled = document.getElementById("app")?.dataset.localAuth === "true";
const mailboxAccess = document.getElementById("app")?.dataset.mailboxAccess !== "false";
const assetRevision = document.getElementById("app")?.dataset.assetRevision || "dev";
const themeOptions = computed(() => [
	{ value: "light", label: t("Light"), icon: "bi-sun" },
	{ value: "dark", label: t("Dark"), icon: "bi-moon-stars" },
	{ value: "auto", label: t("System"), icon: "bi-display" },
]);
const themeLabel = computed(
	() => themeOptions.value.find((option) => option.value === themePreference.value)?.label || t("System"),
);

async function clearNotifications(expired) {
	try {
		if ("serviceWorker" in navigator) {
			const worker = await navigator.serviceWorker.getRegistration();
			if (expired()) return;
			if (worker?.active) {
				await setOTPNotificationPreference(worker, false).catch(() => {});
				if (expired()) return;
				const subscription = await worker.pushManager?.getSubscription();
				if (expired()) return;
				if (subscription) await subscription.unsubscribe();
				if (expired()) return;
				const notifications = await worker.getNotifications({ tag: "mim-devlab-otp" });
				if (expired()) return;
				for (const notification of notifications) notification.close();
			}
		}
	} catch {
		// Signing out still revokes the server-side session if device cleanup fails.
	}
}

async function signOut() {
	if (signOutPending.value || signedOut.value || signOutUnknown.value) return;
	if (!window.dispatchEvent(new Event("devlab-before-sign-out", { cancelable: true }))) return;
	signOutPending.value = true;
	let cleanupTimer;
	let cleanupExpired = false;
	await Promise.race([
		clearNotifications(() => cleanupExpired),
		new Promise((resolve) => {
			cleanupTimer = setTimeout(() => {
				cleanupExpired = true;
				resolve();
			}, 5000);
		}),
	]);
	clearTimeout(cleanupTimer);
	const controller = new AbortController();
	const requestTimer = setTimeout(() => controller.abort(), 10000);
	try {
		const response = await fetch(resolve("/auth/logout"), {
			method: "POST",
			credentials: "same-origin",
			signal: controller.signal,
		});
		if (!response.ok) throw new Error("Unable to sign out");
		signedOut.value = true;
		allowSignOutUnload();
		window.location.assign(resolve("/auth/signed-out"));
	} catch {
		resetSignOutUnload();
		if (!signedOut.value) signOutUnknown.value = true;
	} finally {
		clearTimeout(requestTimer);
		signOutPending.value = false;
	}
}

defineProps({
	modals: {
		type: Boolean,
		default: false,
	},
	navbar: {
		type: Boolean,
		default: false,
	},
});

function loadInfo() {
	get(resolve("/api/v1/info"), false, (response) => {
		mailbox.appInfo = response.data;
		modal("AppInfoModal").show();
	});
}

function signInAgain() {
	resetSignOutUnload();
	window.location.assign(resolve("/auth/login"));
}

function requestNotifications() {
	if (!("Notification" in window)) {
		alert("This browser does not support desktop notifications");
	} else if (Notification.permission !== "denied") {
		Notification.requestPermission().then((permission) => {
			if (permission === "granted") {
				mailbox.notificationsEnabled = true;
			}

			modal("EnableNotificationsModal").hide();
		});
	}
}
</script>

<template>
	<template v-if="navbar">
		<Button
			type="button"
			variant="ghost"
			size="sm"
			class="devlab-language-trigger"
			:lang="locale === 'ar' ? 'en' : 'ar'"
			:aria-label="locale === 'ar' ? 'Switch to English' : 'التبديل إلى العربية'"
			:title="locale === 'ar' ? 'Switch to English' : 'التبديل إلى العربية'"
			@click="setLocale(locale === 'ar' ? 'en' : 'ar')"
		>
			{{ locale === "ar" ? "English" : "العربية" }}
		</Button>
		<div class="dropdown devlab-appearance">
			<Button
				type="button"
				variant="ghost"
				size="sm"
				class="devlab-appearance-trigger"
				data-bs-toggle="dropdown"
				aria-haspopup="true"
				aria-expanded="false"
				:aria-label="t('Appearance: {mode}', { mode: themeLabel })"
				:title="t('Change appearance')"
			>
				<i class="bi" :class="resolvedTheme === 'dark' ? 'bi-moon-stars' : 'bi-sun'" aria-hidden="true"></i>
				<span class="d-none d-md-inline">{{ t("Appearance") }}</span>
			</Button>
			<ul class="dropdown-menu dropdown-menu-end devlab-appearance-menu" :aria-label="t('Appearance')">
				<li>
					<span class="dropdown-header">{{ t("Appearance") }}</span>
				</li>
				<li v-for="option in themeOptions" :key="option.value">
					<button
						type="button"
						class="dropdown-item"
						:class="{ active: themePreference === option.value }"
						:aria-pressed="themePreference === option.value"
						@click="setThemePreference(option.value)"
					>
						<i class="bi" :class="option.icon" aria-hidden="true"></i>
						<span>{{ option.label }}</span>
						<i
							v-if="themePreference === option.value"
							class="bi bi-check2 devlab-selection-icon"
							aria-hidden="true"
						></i>
					</button>
				</li>
			</ul>
		</div>
		<Button
			v-if="localAuthEnabled"
			type="button"
			variant="ghost"
			size="sm"
			:title="t('Sign out')"
			:disabled="signOutPending || signedOut || signOutUnknown"
			@click="signOut()"
		>
			{{ t("Sign out") }}
		</Button>
		<span v-if="signedOut" class="text-muted-foreground text-xs" role="status">{{
			t("Signed out. Reload to sign in again.")
		}}</span>
		<span v-if="signOutUnknown" class="text-muted-foreground text-xs" role="status">{{
			t("Could not confirm sign-out. Sign in again to continue.")
		}}</span>
		<Button v-if="signedOut || signOutUnknown" type="button" variant="outline" size="sm" @click="signInAgain">
			{{ t("Sign in again") }}
		</Button>
		<Button
			v-if="mailboxAccess"
			type="button"
			variant="ghost"
			size="icon-sm"
			data-shell-about="mim-devlab"
			:title="t('About MIM DevLab')"
			:aria-label="t('About MIM DevLab')"
			@click="loadInfo()"
		>
			<i class="bi bi-info-circle" aria-hidden="true"></i>
		</Button>
		<Button
			as="a"
			:href="resolve('/api/v1/')"
			target="_blank"
			variant="ghost"
			size="icon-sm"
			class="no-icon"
			data-shell-docs="local"
			:title="t('API documentation')"
			:aria-label="t('API documentation')"
			rel="noopener noreferrer"
		>
			<i class="bi bi-book" aria-hidden="true"></i>
		</Button>
		<Button
			v-if="mailboxAccess && mailbox.connected && mailbox.notificationsSupported && !mailbox.notificationsEnabled"
			type="button"
			variant="ghost"
			size="icon-sm"
			data-bs-toggle="modal"
			data-bs-target="#EnableNotificationsModal"
			:title="t('Enable browser notifications')"
			:aria-label="t('Enable browser notifications')"
		>
			<i class="bi bi-bell" aria-hidden="true"></i>
		</Button>
		<Button
			v-if="mailboxAccess && mailbox.notificationsEnabled"
			type="button"
			variant="ghost"
			size="icon-sm"
			:title="t('Disable mailbox notifications')"
			:aria-label="t('Disable mailbox notifications')"
			@click="mailbox.notificationsEnabled = false"
		>
			<i class="bi bi-bell-slash" aria-hidden="true"></i>
		</Button>
	</template>

	<template v-else-if="modals">
		<!-- Modals -->
		<div
			id="AppInfoModal"
			class="modal modal-xl fade"
			tabindex="-1"
			aria-labelledby="AppInfoModalLabel"
			aria-hidden="true"
			data-about-brand="mim-devlab"
		>
			<div class="modal-dialog">
				<div v-if="mailbox.appInfo.RuntimeStats" class="modal-content">
					<div class="modal-header">
						<div class="devlab-about-brand">
							<img
								:src="resolve('/favicon.svg?' + assetRevision)"
								alt=""
								width="40"
								height="40"
								data-brand-mark="mim-devlab"
							/>
							<h5 id="AppInfoModalLabel" class="modal-title mb-0">
								<bdi dir="ltr">MIM DevLab</bdi>
								<code>({{ mailbox.appInfo.Version }})</code>
							</h5>
						</div>
						<button type="button" class="btn-close" data-bs-dismiss="modal" aria-label="Close"></button>
					</div>
					<div class="modal-body">
						<div class="flex flex-col gap-3">
							<a
								:href="resolve('/api/v1/')"
								:class="buttonVariants({ variant: 'default', size: 'default' }) + ' w-full'"
								data-about-docs="local"
								target="_blank"
								rel="noopener noreferrer"
							>
								<i class="bi bi-braces" aria-hidden="true"></i>
								{{ t("API documentation") }}
							</a>
							<dl
								class="devlab-about-metrics m-0 grid grid-cols-3 divide-x divide-border overflow-hidden rounded-md border border-border"
							>
								<div class="px-3 py-3 text-center">
									<dt class="text-muted-foreground mb-1 text-xs font-medium">
										{{ t("Database size") }}
									</dt>
									<dd class="mb-0 text-sm font-semibold tabular-nums">
										{{ getFileSize(mailbox.appInfo.DatabaseSize) }}
									</dd>
								</div>
								<div class="px-3 py-3 text-center">
									<dt class="text-muted-foreground mb-1 text-xs font-medium">
										{{ t("RAM usage") }}
									</dt>
									<dd class="mb-0 text-sm font-semibold tabular-nums">
										{{ getFileSize(mailbox.appInfo.RuntimeStats.Memory) }}
									</dd>
								</div>
								<div class="px-3 py-3 text-center">
									<dt class="text-muted-foreground mb-1 text-xs font-medium">
										{{ t("Up since") }}
									</dt>
									<dd class="mb-0 text-sm font-semibold tabular-nums">
										{{ secondsToRelative(mailbox.appInfo.RuntimeStats.Uptime) }}
									</dd>
								</div>
							</dl>
						</div>
					</div>
					<div class="modal-footer flex items-center gap-2">
						<p class="text-muted-foreground me-auto mb-0 text-xs" data-about-attribution="oss">
							Based on the work of
							<a
								href="https://github.com/axllent/mailpit"
								target="_blank"
								rel="noopener noreferrer"
								class="text-muted-foreground underline-offset-2 hover:underline"
								>the original open-source project</a
							>
							by
							<a
								href="https://github.com/axllent"
								target="_blank"
								rel="noopener noreferrer"
								class="text-muted-foreground underline-offset-2 hover:underline"
								>Ralph Slooten</a
							>.
						</p>
						<Button type="button" variant="outline" size="sm" data-bs-dismiss="modal">{{
							t("Close")
						}}</Button>
					</div>
				</div>
			</div>
		</div>

		<div
			id="EnableNotificationsModal"
			class="modal fade"
			tabindex="-1"
			aria-labelledby="EnableNotificationsModalLabel"
			aria-hidden="true"
		>
			<div class="modal-dialog modal-lg">
				<div class="modal-content">
					<div class="modal-header">
						<h5 id="EnableNotificationsModalLabel" class="modal-title">Enable browser notifications?</h5>
						<button type="button" class="btn-close" data-bs-dismiss="modal" aria-label="Close"></button>
					</div>
					<div class="modal-body">
						<p class="h4">Get browser notifications when MIM DevLab receives new messages?</p>
						<p>
							Note that your browser will ask you for confirmation when you click
							<code>enable notifications</code>, and that you must have MIM DevLab open in a browser tab
							to be able to receive the notifications.
						</p>
					</div>
					<div class="modal-footer flex gap-2">
						<Button type="button" variant="outline" size="sm" data-bs-dismiss="modal">{{
							t("Cancel")
						}}</Button>
						<Button type="button" variant="default" size="sm" @click="requestNotifications">
							{{ t("Enable notifications") }}
						</Button>
					</div>
				</div>
			</div>
		</div>

		<Settings />
	</template>

	<AjaxLoader :loading="loading" />
</template>
