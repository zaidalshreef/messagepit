<script setup>
import { ref, onMounted, inject } from "vue";
import { MailWarning, X } from "lucide-vue-next";
import { mailbox } from "../stores/mailbox";
import { smsStore } from "../stores/sms";
import { webhooksStore } from "../stores/webhooks";
import { useCommon } from "../composables/useCommon";
import { t } from "../stores/locale";

const eventBus = inject("eventBus");
const { resolve } = useCommon();
const assetRevision = document.getElementById("app")?.dataset.assetRevision || "dev";

const toastMessage = ref(false);
const reconnectRefresh = ref(false);
const socketURI = ref(false);
const socketLastConnection = ref(0);
const socketBreaks = ref(0);
const pauseNotifications = ref(false);
const version = ref(false);
const clientErrors = ref([]);
let toastHideTimer = null;

function browserNotify(title, message) {
	if (!("Notification" in window)) {
		return;
	}

	if (mailbox.notificationsEnabled && Notification.permission === "granted") {
		const options = {
			body: message,
			icon: resolve("/notification.png?" + assetRevision),
		};

		if ("serviceWorker" in navigator && window.isSecureContext) {
			navigator.serviceWorker.ready
				.then((registration) => registration.showNotification(title, options))
				.catch(() => {});
		} else {
			new Notification(title, options);
		}
	}
}

function setMessageToast(m) {
	if (mailbox.notificationsEnabled || toastMessage.value) {
		return;
	}

	toastMessage.value = m;
	if (toastHideTimer) clearTimeout(toastHideTimer);
	toastHideTimer = window.setTimeout(() => {
		toastMessage.value = false;
		toastHideTimer = null;
	}, 8000);
}

function closeToast() {
	if (toastHideTimer) clearTimeout(toastHideTimer);
	toastHideTimer = null;
	toastMessage.value = false;
}

function dismissClientError(idx) {
	clientErrors.value.splice(idx, 1);
}

function addClientError(d) {
	d.expire = Date.now() + 5000;
	clientErrors.value.push(d);
}

function errorNotificationCron() {
	window.setTimeout(() => {
		clientErrors.value.forEach((err, idx) => {
			if (err.expire < Date.now()) {
				clientErrors.value.splice(idx, 1);
			}
		});
		errorNotificationCron();
	}, 1000);
}

function socketBreakReset() {
	window.setTimeout(() => {
		socketBreaks.value = 0;
		socketBreakReset();
	}, 15000);
}

function connect() {
	const ws = new WebSocket(socketURI.value);
	ws.onmessage = (e) => {
		let response;
		try {
			response = JSON.parse(e.data);
		} catch {
			return;
		}

		if (response.Type === "new" && response.Data) {
			eventBus.emit("new", response.Data);

			for (const i in response.Data.Tags) {
				if (
					mailbox.tags.findIndex((existing) => {
						return existing.toLowerCase() === response.Data.Tags[i].toLowerCase();
					}) < 0
				) {
					mailbox.tags.push(response.Data.Tags[i]);
					mailbox.tags.sort((a, b) => {
						return a.toLowerCase().localeCompare(b.toLowerCase());
					});
				}
			}

			if (!pauseNotifications.value) {
				pauseNotifications.value = true;
				const from = response.Data.From !== null ? response.Data.From.Address : t("[unknown]");
				const subject = String(response.Data.Subject ?? "").substring(0, 100);
				browserNotify(t("New mail from: {from}", { from }), subject);
				setMessageToast(response.Data);
				window.setTimeout(() => {
					pauseNotifications.value = false;
				}, 2000);
			}
		} else if (response.Type === "prune") {
			window.scrollInPlace = true;
			mailbox.refresh = true;
			window.setTimeout(() => {
				mailbox.refresh = false;
			}, 500);
			eventBus.emit("prune");
		} else if (response.Type === "stats" && response.Data) {
			mailbox.total = response.Data.Total;
			mailbox.unread = response.Data.Unread;

			if (version.value !== response.Data.Version) {
				location.reload();
			}
		} else if (response.Type === "delete" && response.Data) {
			eventBus.emit("delete", response.Data);
		} else if (response.Type === "update" && response.Data) {
			eventBus.emit("update", response.Data);
		} else if (response.Type === "truncate") {
			eventBus.emit("truncate");
		} else if (response.Type === "sms" && response.Data) {
			smsStore.total++;
			if (!response.Data.Read) {
				smsStore.unread++;
			}
			eventBus.emit("sms", response.Data);
		} else if (response.Type === "sms_delete" && response.Data) {
			smsStore.total = Math.max(0, smsStore.total - 1);
			eventBus.emit("sms_delete", response.Data);
		} else if (response.Type === "sms_update" && response.Data) {
			smsStore.messages = smsStore.messages.map((message) =>
				message.ID === response.Data.ID ? { ...message, ...response.Data } : message,
			);
			eventBus.emit("sms_update", response.Data);
		} else if (response.Type === "sms_truncate") {
			smsStore.total = 0;
			smsStore.unread = 0;
			eventBus.emit("sms_truncate");
		} else if (response.Type === "webhook" && response.Data) {
			webhooksStore.total++;
			if (!response.Data.Read) {
				webhooksStore.unread++;
			}
			eventBus.emit("webhook", response.Data);
		} else if (response.Type === "webhook_delete" && response.Data) {
			webhooksStore.total = Math.max(0, webhooksStore.total - 1);
			eventBus.emit("webhook_delete", response.Data);
		} else if (response.Type === "webhook_truncate") {
			webhooksStore.total = 0;
			webhooksStore.unread = 0;
			eventBus.emit("webhook_truncate");
		} else if (response.Type === "error") {
			addClientError(response.Data);
		}
	};

	ws.onopen = () => {
		mailbox.connected = true;
		smsStore.connected = true;
		socketLastConnection.value = Date.now();
		if (reconnectRefresh.value) {
			reconnectRefresh.value = false;
			mailbox.refresh = true;
			window.setTimeout(() => {
				mailbox.refresh = false;
			}, 500);
		}
	};

	ws.onclose = () => {
		if (socketLastConnection.value === 0) {
			console.log("Unable to connect to websocket, disabling websocket support");
			return;
		}

		if (mailbox.connected) {
			socketBreaks.value++;
		}

		mailbox.connected = false;
		smsStore.connected = false;

		if (socketBreaks.value > 3) {
			console.log("Unstable websocket connection, disabling websocket support");
			return;
		}
		if (Date.now() - socketLastConnection.value > 5000) {
			reconnectRefresh.value = true;
		} else {
			reconnectRefresh.value = false;
		}

		setTimeout(() => {
			connect();
		}, 1000);
	};

	ws.onerror = () => {
		ws.close();
	};
}

onMounted(() => {
	const d = document.getElementById("app");
	if (d) {
		version.value = d.dataset.version;
	}

	const proto = location.protocol === "https:" ? "wss" : "ws";
	socketURI.value = proto + "://" + document.location.host + resolve(`/api/events`);

	socketBreakReset();
	connect();

	mailbox.notificationsSupported =
		window.isSecureContext && "Notification" in window && Notification.permission !== "denied";
	mailbox.notificationsEnabled = false;

	errorNotificationCron();
});
</script>

<template>
	<div class="pointer-events-none fixed end-0 bottom-0 z-[60] flex max-w-sm flex-col gap-2 p-3">
		<div
			v-for="(error, i) in clientErrors"
			:key="'error_' + i"
			class="pointer-events-auto overflow-hidden rounded-lg border border-border bg-card text-card-foreground shadow-lg mp-enter"
			role="alert"
			aria-live="assertive"
			aria-atomic="true"
		>
			<div class="flex items-center gap-2 border-b border-border px-3 py-2">
				<span
					class="size-2.5 shrink-0 rounded-full"
					:class="error.Level === 'warning' ? 'bg-secondary' : 'bg-destructive'"
					aria-hidden="true"
				></span>
				<strong class="min-w-0 flex-1 truncate text-sm">{{ error.Type }}</strong>
				<small class="text-xs text-muted-foreground">{{ error.IP }}</small>
				<button
					type="button"
					class="grid size-7 place-items-center rounded-md text-muted-foreground hover:bg-accent hover:text-foreground"
					:aria-label="t('Close')"
					@click="dismissClientError(i)"
				>
					<X class="size-3.5" aria-hidden="true" />
				</button>
			</div>
			<div class="px-3 py-2 text-sm">{{ error.Message }}</div>
		</div>

		<div
			v-if="toastMessage"
			id="messageToast"
			class="pointer-events-auto overflow-hidden rounded-lg border border-border bg-card text-card-foreground shadow-lg mp-enter"
			role="alert"
			aria-live="assertive"
			aria-atomic="true"
		>
			<div class="flex items-center gap-2 border-b border-border px-3 py-2">
				<MailWarning class="size-4 shrink-0 text-primary" aria-hidden="true" />
				<strong class="min-w-0 flex-1 truncate text-sm">
					<RouterLink
						:to="'/view/' + toastMessage.ID"
						class="text-foreground underline-offset-2 hover:underline"
						@click="closeToast"
						>{{ t("New message") }}</RouterLink
					>
				</strong>
				<button
					type="button"
					class="grid size-7 place-items-center rounded-md text-muted-foreground hover:bg-accent hover:text-foreground"
					:aria-label="t('Close')"
					@click="closeToast"
				>
					<X class="size-3.5" aria-hidden="true" />
				</button>
			</div>
			<div class="px-3 py-2 text-sm">
				<RouterLink
					:to="'/view/' + toastMessage.ID"
					class="block truncate text-muted-foreground underline-offset-2 hover:text-foreground hover:underline"
					@click="closeToast"
				>
					<template v-if="toastMessage.Subject !== ''">{{ toastMessage.Subject }}</template>
					<template v-else>{{ t("[ no subject ]") }}</template>
				</RouterLink>
			</div>
		</div>
	</div>
</template>
