<script setup>
import { computed } from "vue";
import { Bell, BellOff, BookOpen, Braces, Check, Info, Monitor, MoonStar, Sun } from "lucide-vue-next";
import AjaxLoader from "./AjaxLoader.vue";
import Settings from "./AppSettings.vue";
import { Button, buttonVariants } from "@/components/ui/button";
import {
	Dialog,
	DialogContent,
	DialogDescription,
	DialogFooter,
	DialogHeader,
	DialogTitle,
} from "@/components/ui/dialog";
import {
	DropdownMenu,
	DropdownMenuContent,
	DropdownMenuItem,
	DropdownMenuLabel,
	DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { mailbox } from "../stores/mailbox";
import { useCommon } from "../composables/useCommon";
import { setOTPNotificationPreference } from "../pwa";
import { resolvedTheme, setThemePreference, themePreference } from "../stores/theme";
import { locale, setLocale, t } from "../stores/locale";
import { allowSignOutUnload, resetSignOutUnload, signedOut, signOutPending, signOutUnknown } from "../stores/session";

const { loading, get, resolve, getFileSize, secondsToRelative } = useCommon();
const localAuthEnabled = document.getElementById("app")?.dataset.localAuth === "true";
const mailboxAccess = document.getElementById("app")?.dataset.mailboxAccess !== "false";
const assetRevision = document.getElementById("app")?.dataset.assetRevision || "dev";
const themeOptions = computed(() => [
	{ value: "light", label: t("Light"), icon: Sun },
	{ value: "dark", label: t("Dark"), icon: MoonStar },
	{ value: "auto", label: t("System"), icon: Monitor },
]);
const themeLabel = computed(
	() => themeOptions.value.find((option) => option.value === themePreference.value)?.label || t("System"),
);

const aboutOpen = computed({
	get: () => mailbox.aboutDialogOpen,
	set: (v) => {
		mailbox.aboutDialogOpen = v;
	},
});

const notificationsOpen = computed({
	get: () => mailbox.notificationsDialogOpen,
	set: (v) => {
		mailbox.notificationsDialogOpen = v;
	},
});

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
		new Promise((resolvePromise) => {
			cleanupTimer = setTimeout(() => {
				cleanupExpired = true;
				resolvePromise();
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
		mailbox.aboutDialogOpen = true;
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
			mailbox.notificationsDialogOpen = false;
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

		<DropdownMenu>
			<DropdownMenuTrigger as-child>
				<Button
					type="button"
					variant="ghost"
					size="sm"
					class="devlab-appearance-trigger"
					:aria-label="t('Appearance: {mode}', { mode: themeLabel })"
					:title="t('Change appearance')"
				>
					<MoonStar v-if="resolvedTheme === 'dark'" class="size-4" aria-hidden="true" />
					<Sun v-else class="size-4" aria-hidden="true" />
					<span class="hidden md:inline">{{ t("Appearance") }}</span>
				</Button>
			</DropdownMenuTrigger>
			<DropdownMenuContent align="end" class="devlab-appearance-menu w-44" :aria-label="t('Appearance')">
				<DropdownMenuLabel>{{ t("Appearance") }}</DropdownMenuLabel>
				<DropdownMenuItem
					v-for="option in themeOptions"
					:key="option.value"
					class="gap-2"
					:aria-pressed="themePreference === option.value"
					@select="setThemePreference(option.value)"
				>
					<component :is="option.icon" class="size-4 shrink-0" aria-hidden="true" />
					<span class="flex-1">{{ option.label }}</span>
					<Check v-if="themePreference === option.value" class="size-4 text-primary" aria-hidden="true" />
				</DropdownMenuItem>
			</DropdownMenuContent>
		</DropdownMenu>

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
		<span v-if="signedOut" class="text-xs text-muted-foreground" role="status">{{
			t("Signed out. Reload to sign in again.")
		}}</span>
		<span v-if="signOutUnknown" class="text-xs text-muted-foreground" role="status">{{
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
			<Info class="size-4" aria-hidden="true" />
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
			<BookOpen class="size-4" aria-hidden="true" />
		</Button>
		<Button
			v-if="mailboxAccess && mailbox.connected && mailbox.notificationsSupported && !mailbox.notificationsEnabled"
			type="button"
			variant="ghost"
			size="icon-sm"
			:title="t('Enable browser notifications')"
			:aria-label="t('Enable browser notifications')"
			@click="mailbox.notificationsDialogOpen = true"
		>
			<Bell class="size-4" aria-hidden="true" />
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
			<BellOff class="size-4" aria-hidden="true" />
		</Button>
	</template>

	<template v-else-if="modals">
		<Dialog v-model:open="aboutOpen">
			<DialogContent
				id="AppInfoModal"
				class="sm:max-w-lg"
				:class="{show: aboutOpen }"
				data-about-brand="mim-devlab"
				:close-label="t('Close')"
			>
				<template v-if="mailbox.appInfo.RuntimeStats">
					<DialogHeader>
						<div class="devlab-about-brand flex items-center gap-3">
							<img
								:src="resolve('/favicon.svg?' + assetRevision)"
								alt=""
								width="40"
								height="40"
								data-brand-mark="mim-devlab"
							/>
							<DialogTitle id="AppInfoModalLabel" class="flex flex-wrap items-baseline gap-2">
								<bdi dir="ltr">MIM DevLab</bdi>
								<code class="text-xs font-normal text-muted-foreground"
									>({{ mailbox.appInfo.Version }})</code
								>
							</DialogTitle>
						</div>
					</DialogHeader>
					<div class="grid gap-3">
						<a
							:href="resolve('/api/v1/')"
							:class="buttonVariants({ variant: 'default', size: 'default' }) + ' w-full'"
							data-about-docs="local"
							target="_blank"
							rel="noopener noreferrer"
						>
							<Braces class="size-4" aria-hidden="true" />
							{{ t("API documentation") }}
						</a>
						<dl
							class="devlab-about-metrics m-0 grid grid-cols-3 divide-x divide-border overflow-hidden rounded-md border border-border"
						>
							<div class="px-3 py-3 text-center">
								<dt class="mb-1 text-xs font-medium text-muted-foreground">{{ t("Database size") }}</dt>
								<dd class="mb-0 text-sm font-semibold tabular-nums">
									{{ getFileSize(mailbox.appInfo.DatabaseSize) }}
								</dd>
							</div>
							<div class="px-3 py-3 text-center">
								<dt class="mb-1 text-xs font-medium text-muted-foreground">{{ t("RAM usage") }}</dt>
								<dd class="mb-0 text-sm font-semibold tabular-nums">
									{{ getFileSize(mailbox.appInfo.RuntimeStats.Memory) }}
								</dd>
							</div>
							<div class="px-3 py-3 text-center">
								<dt class="mb-1 text-xs font-medium text-muted-foreground">{{ t("Up since") }}</dt>
								<dd class="mb-0 text-sm font-semibold tabular-nums">
									{{ secondsToRelative(mailbox.appInfo.RuntimeStats.Uptime) }}
								</dd>
							</div>
						</dl>
					</div>
					<DialogFooter class="sm:justify-between">
						<p class="me-auto mb-0 text-xs text-muted-foreground" data-about-attribution="oss">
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
						<Button type="button" variant="outline" size="sm" @click="aboutOpen = false">{{
							t("Close")
						}}</Button>
					</DialogFooter>
				</template>
			</DialogContent>
		</Dialog>

		<Dialog v-model:open="notificationsOpen">
			<DialogContent id="EnableNotificationsModal" class="sm:max-w-lg" :close-label="t('Close')">
				<DialogHeader>
					<DialogTitle id="EnableNotificationsModalLabel">Enable browser notifications?</DialogTitle>
					<DialogDescription>
						Get browser notifications when MIM DevLab receives new messages?
					</DialogDescription>
				</DialogHeader>
				<p class="text-sm text-muted-foreground">
					Note that your browser will ask you for confirmation when you click
					<code class="rounded bg-muted px-1 py-0.5 font-mono text-xs">enable notifications</code>, and that
					you must have MIM DevLab open in a browser tab to be able to receive the notifications.
				</p>
				<DialogFooter>
					<Button type="button" variant="outline" size="sm" @click="notificationsOpen = false">{{
						t("Cancel")
					}}</Button>
					<Button type="button" variant="default" size="sm" @click="requestNotifications">
						{{ t("Enable notifications") }}
					</Button>
				</DialogFooter>
			</DialogContent>
		</Dialog>

		<Settings />
	</template>

	<AjaxLoader :loading="loading" />
</template>
