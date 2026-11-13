<script setup>
import AjaxLoader from "./AjaxLoader.vue";
import Settings from "./AppSettings.vue";
import { computed } from "vue";
import { mailbox } from "../stores/mailbox";
import { useCommon } from "../composables/useCommon";
import { setOTPNotificationPreference } from "../pwa";
import { resolvedTheme, setThemePreference, themePreference } from "../stores/theme";
import { locale, setLocale, t } from "../stores/locale";

const { loading, get, resolve, getFileSize, secondsToRelative, modal } = useCommon();
const localAuthEnabled = document.getElementById("app")?.dataset.localAuth === "true";
const mailboxAccess = document.getElementById("app")?.dataset.mailboxAccess !== "false";
const themeOptions = computed(() => [
	{ value: "light", label: t("Light"), icon: "bi-sun" },
	{ value: "dark", label: t("Dark"), icon: "bi-moon-stars" },
	{ value: "auto", label: t("System"), icon: "bi-display" },
]);
const themeLabel = computed(
	() => themeOptions.value.find((option) => option.value === themePreference.value)?.label || t("System"),
);

async function signOut() {
	try {
		if ("serviceWorker" in navigator) {
			const worker = await navigator.serviceWorker.getRegistration();
			if (worker?.active) {
				await setOTPNotificationPreference(worker, false).catch(() => {});
				const subscription = await worker.pushManager?.getSubscription();
				if (subscription) await subscription.unsubscribe();
				for (const notification of await worker.getNotifications({ tag: "mim-devlab-otp" }))
					notification.close();
			}
		}
	} catch {
		// Signing out still revokes the server-side session if device cleanup fails.
	}
	try {
		const response = await fetch(resolve("/auth/logout"), { method: "POST", credentials: "same-origin" });
		if (!response.ok) throw new Error("Unable to sign out");
		window.location.assign(resolve("/auth/signed-out"));
	} catch {
		alert(t("Unable to sign out. Please try again."));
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

const isEdgeBuild = computed(() => {
	const re = /^(v\d+.\d+.\d+-)/i;
	return re.test(mailbox.appInfo.Version);
});

function loadInfo() {
	get(resolve("/api/v1/info"), false, (response) => {
		mailbox.appInfo = response.data;
		modal("AppInfoModal").show();
	});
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
		<button
			type="button"
			class="btn btn-sm devlab-language-trigger"
			:lang="locale === 'ar' ? 'en' : 'ar'"
			:aria-label="locale === 'ar' ? 'Switch to English' : 'التبديل إلى العربية'"
			:title="locale === 'ar' ? 'Switch to English' : 'التبديل إلى العربية'"
			@click="setLocale(locale === 'ar' ? 'en' : 'ar')"
		>
			{{ locale === "ar" ? "English" : "العربية" }}
		</button>
		<div class="dropdown devlab-appearance">
			<button
				type="button"
				class="btn btn-sm devlab-appearance-trigger"
				data-bs-toggle="dropdown"
				aria-haspopup="true"
				aria-expanded="false"
				:aria-label="t('Appearance: {mode}', { mode: themeLabel })"
				:title="t('Change appearance')"
			>
				<i class="bi" :class="resolvedTheme === 'dark' ? 'bi-moon-stars' : 'bi-sun'" aria-hidden="true"></i>
				<span class="d-none d-md-inline">{{ t("Appearance") }}</span>
			</button>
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
		<button v-if="localAuthEnabled" class="btn btn-sm text-white px-2" :title="t('Sign out')" @click="signOut()">
			{{ t("Sign out") }}
		</button>
		<button
			v-if="mailboxAccess"
			class="btn btn-sm text-white opacity-75 px-2"
			:title="t('About MIM DevLab')"
			:aria-label="t('About MIM DevLab')"
			@click="loadInfo()"
		>
			<i class="bi bi-info-circle-fill"></i>
		</button>
		<a
			:href="resolve('/api/v1/')"
			target="_blank"
			class="btn btn-sm text-white opacity-75 px-2 no-icon"
			:title="t('API documentation')"
			:aria-label="t('API documentation')"
			rel="noopener noreferrer"
		>
			<i class="bi bi-book"></i>
		</a>
		<button
			v-if="mailboxAccess && mailbox.connected && mailbox.notificationsSupported && !mailbox.notificationsEnabled"
			class="btn btn-sm text-white opacity-75 px-2"
			data-bs-toggle="modal"
			data-bs-target="#EnableNotificationsModal"
			:title="t('Enable browser notifications')"
			:aria-label="t('Enable browser notifications')"
		>
			<i class="bi bi-bell"></i>
		</button>
		<button
			v-if="mailboxAccess && mailbox.notificationsEnabled"
			class="btn btn-sm text-white opacity-75 px-2"
			:title="t('Disable mailbox notifications')"
			:aria-label="t('Disable mailbox notifications')"
			@click="mailbox.notificationsEnabled = false"
		>
			<i class="bi bi-bell-slash"></i>
		</button>
		<button
			v-if="mailboxAccess"
			class="btn btn-sm text-white opacity-75 px-2"
			data-bs-toggle="modal"
			data-bs-target="#SettingsModal"
			:title="t('MIM DevLab UI settings')"
			:aria-label="t('MIM DevLab UI settings')"
		>
			<i class="bi bi-gear-fill"></i>
		</button>
	</template>

	<template v-else-if="modals">
		<!-- Modals -->
		<div
			id="AppInfoModal"
			class="modal modal-xl fade"
			tabindex="-1"
			aria-labelledby="AppInfoModalLabel"
			aria-hidden="true"
		>
			<div class="modal-dialog">
				<div v-if="mailbox.appInfo.RuntimeStats" class="modal-content">
					<div class="modal-header">
						<h5 id="AppInfoModalLabel" class="modal-title">
							MIM DevLab
							<code>({{ mailbox.appInfo.Version }})</code>
							<span v-if="isEdgeBuild" class="badge bg-info text-dark ms-2">edge build</span>
						</h5>
						<button type="button" class="btn-close" data-bs-dismiss="modal" aria-label="Close"></button>
					</div>
					<div class="modal-body">
						<div class="row g-3">
							<div v-if="mailbox.appInfo.LatestVersion != 'disabled'" class="col-12">
								<div v-if="mailbox.appInfo.LatestVersion == ''">
									<div class="alert alert-warning mb-0">
										There might be a newer version available. The check failed.
									</div>
								</div>
								<div v-else-if="mailbox.appInfo.Version != mailbox.appInfo.LatestVersion">
									<a
										class="btn btn-warning d-block"
										:href="
											'https://github.com/coreydaley/messagepit/releases/tag/' +
											mailbox.appInfo.LatestVersion
										"
									>
										A newer upstream version ({{ mailbox.appInfo.LatestVersion }}) is available.
									</a>
								</div>
							</div>
							<div class="col-12">
								<RouterLink to="/api/v1/" class="btn btn-primary w-100" target="_blank">
									<i class="bi bi-braces"></i>
									OpenAPI / Swagger API documentation
								</RouterLink>
							</div>
							<div class="col-sm-6">
								<a
									class="btn btn-primary w-100"
									href="https://github.com/coreydaley/messagepit"
									target="_blank"
								>
									<i class="bi bi-github"></i>
									Github
								</a>
							</div>
							<div class="col-sm-6">
								<a
									class="btn btn-primary w-100"
									href="https://github.com/coreydaley/messagepit#readme"
									target="_blank"
								>
									Documentation
								</a>
							</div>
							<div class="col-4">
								<div class="card border-secondary text-center h-100">
									<div class="card-header small">Database size</div>
									<div class="card-body text-muted d-flex align-items-center justify-content-center">
										<h5 class="card-title mb-0">
											{{ getFileSize(mailbox.appInfo.DatabaseSize) }}
										</h5>
									</div>
								</div>
							</div>
							<div class="col-4">
								<div class="card border-secondary text-center h-100">
									<div class="card-header small">RAM usage</div>
									<div class="card-body text-muted d-flex align-items-center justify-content-center">
										<h5 class="card-title mb-0">
											{{ getFileSize(mailbox.appInfo.RuntimeStats.Memory) }}
										</h5>
									</div>
								</div>
							</div>
							<div class="col-4">
								<div class="card border-secondary text-center h-100">
									<div class="card-header small">Up since</div>
									<div class="card-body text-muted d-flex align-items-center justify-content-center">
										<h5 class="card-title mb-0">
											{{ secondsToRelative(mailbox.appInfo.RuntimeStats.Uptime) }}
										</h5>
									</div>
								</div>
							</div>
						</div>
					</div>
					<div class="modal-footer d-flex align-items-center">
						<p class="text-muted small mb-0 me-auto">
							Based on the work of
							<a href="https://github.com/axllent/mailpit" target="_blank" class="text-muted"
								>the original open-source project</a
							>
							by
							<a href="https://github.com/axllent" target="_blank" class="text-muted">Ralph Slooten</a>.
						</p>
						<button type="button" class="btn btn-outline-secondary" data-bs-dismiss="modal">Close</button>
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
					<div class="modal-footer">
						<button type="button" class="btn btn-outline-secondary" data-bs-dismiss="modal">Cancel</button>
						<button type="button" class="btn btn-success" @click="requestNotifications">
							Enable notifications
						</button>
					</div>
				</div>
			</div>
		</div>

		<Settings />
	</template>

	<AjaxLoader :loading="loading" />
</template>
