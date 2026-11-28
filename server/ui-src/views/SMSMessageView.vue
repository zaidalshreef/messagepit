<script setup>
import { ref, computed, watch, onMounted, onUnmounted, inject, nextTick } from "vue";
import { useRoute, useRouter } from "vue-router";
import About from "../components/AppAbout.vue";
import AjaxLoader from "../components/AjaxLoader.vue";
import DevLabBrand from "../components/DevLabBrand.vue";
import SMSMediaLinks from "../components/SMSMediaLinks.vue";
import SMSFeedback from "../components/SMSFeedback.vue";
import SMSScheduleStatus from "../components/SMSScheduleStatus.vue";
import SMSQueueStatus from "../components/SMSQueueStatus.vue";
import { createCoalescedRefresh } from "../composables/coalescedRefresh";
import { useCommon } from "../composables/useCommon";
import { smsStore } from "../stores/sms";
import { t } from "../stores/locale";
import axios from "axios";
import dayjs from "dayjs";

const route = useRoute();
const router = useRouter();
const eventBus = inject("eventBus");

const { loading, get, del, put, resolve, formatNumber, handleError } = useCommon();

const message = ref(false);
const messagesList = ref([]);
const errorMessage = ref(false);
const bodyNotice = ref("");
const bodyNoticeRegion = ref(null);
const bodyPending = ref(false);
const mediaRefreshFailed = ref(false);
const tick = ref(0);
const pendingMediaIDs = new Set();
const failedMediaIDs = new Set();
const sidebarMedia = Symbol("sidebar media counts");
let messageLoadVersion = 0;
let openingMessage = false;
let refreshAfterMessageLoad = false;
let sidebarLoadVersion = 0;
let sidebarLoadPending = false;
let refreshAfterSidebarLoad = false;
let activeMediaID = null;

const mediaRefresh = createCoalescedRefresh(async (signal) => {
	while (pendingMediaIDs.size && !signal.aborted) {
		const id = pendingMediaIDs.values().next().value;
		pendingMediaIDs.delete(id);
		activeMediaID = id;
		try {
			if (id === sidebarMedia) {
				const version = sidebarLoadVersion;
				const response = await axios.get(resolve("/api/v1/sms/messages"), {
					params: { limit: 50 },
					signal,
					timeout: 10000,
				});
				if (signal.aborted || version !== sidebarLoadVersion) continue;
				if (!Array.isArray(response.data.messages)) throw new Error("Invalid SMS list");
				const counts = new Map(response.data.messages.map((item) => [item.ID, item.MediaCount]));
				const update = (item) => (counts.has(item.ID) ? { ...item, MediaCount: counts.get(item.ID) } : item);
				messagesList.value = messagesList.value.map(update);
				smsStore.messages = smsStore.messages.map(update);
			} else {
				const response = await axios.get(resolve(`/api/v1/sms/message/${encodeURIComponent(id)}`), {
					signal,
					timeout: 10000,
				});
				if (signal.aborted) return;
				if (response.data.ID !== id || (response.data.MediaURLs && !Array.isArray(response.data.MediaURLs))) {
					throw new Error("Invalid SMS detail");
				}
				const urls = response.data.MediaURLs || [];
				const types = response.data.DeclaredMediaContentTypes || [];
				if (!Array.isArray(types)) throw new Error("Invalid SMS media types");
				if (message.value?.ID === id && route.params.id === id) {
					message.value = { ...message.value, MediaURLs: urls, DeclaredMediaContentTypes: types };
				}
				handleWSUpdate({ ID: id, MediaCount: urls.length });
				smsStore.messages = smsStore.messages.map((item) =>
					item.ID === id ? { ...item, MediaCount: urls.length } : item,
				);
			}
			failedMediaIDs.delete(id);
		} catch {
			if (
				!signal.aborted &&
				(id === sidebarMedia || message.value?.ID === id || messagesList.value.some((item) => item.ID === id))
			) {
				failedMediaIDs.add(id);
			}
		} finally {
			activeMediaID = null;
		}
		mediaRefreshFailed.value = failedMediaIDs.size > 0;
	}
});

function retryMediaRefresh() {
	for (const id of failedMediaIDs) pendingMediaIDs.add(id);
	mediaRefresh.request();
}

const previousID = computed(() => {
	const l = messagesList.value.length;
	if (!message.value || !l) return false;
	let id = false;
	for (let x = 0; x < l; x++) {
		if (messagesList.value[x].ID === message.value.ID) return id;
		id = messagesList.value[x].ID;
	}
	return false;
});

const nextID = computed(() => {
	const l = messagesList.value.length;
	if (!message.value || !l) return false;
	let id = false;
	for (let x = l - 1; x > 0; x--) {
		if (messagesList.value[x].ID === message.value.ID) return id;
		id = messagesList.value[x].ID;
	}
	return id;
});

function loadMessage() {
	const version = ++messageLoadVersion;
	message.value = false;
	bodyNotice.value = "";
	const id = route.params.id;
	openingMessage = true;
	get(
		resolve(`/api/v1/sms/message/${id}`),
		false,
		(response) => {
			if (version !== messageLoadVersion || route.params.id !== id) return;
			openingMessage = false;
			errorMessage.value = false;
			message.value = response.data;
			if (!message.value.Read) {
				put(resolve(`/api/v1/sms/message/${id}/read`), {}, () => {
					if (version !== messageLoadVersion || message.value?.ID !== id) return;
					message.value.Read = true;
					handleWSUpdate({ ID: id, Read: true });
					if (smsStore.unread > 0) smsStore.unread--;
				});
			}
			nextTick(() => scrollSidebarToCurrent());
			if (refreshAfterMessageLoad) {
				refreshAfterMessageLoad = false;
				pendingMediaIDs.add(id);
				mediaRefresh.request();
			}
		},
		() => {
			if (version !== messageLoadVersion || route.params.id !== id) return;
			openingMessage = false;
			refreshAfterMessageLoad = false;
			errorMessage.value = "Message not found";
		},
	);
}

function loadMessagesList() {
	const version = ++sidebarLoadVersion;
	sidebarLoadPending = true;
	get(
		resolve("/api/v1/sms/messages"),
		{ limit: 50 },
		(response) => {
			if (version !== sidebarLoadVersion) return;
			sidebarLoadPending = false;
			smsStore.total = response.data.total;
			smsStore.unread = response.data.unread;
			smsStore.messages = response.data.messages;
			messagesList.value = [...smsStore.messages];
			if (refreshAfterSidebarLoad) {
				refreshAfterSidebarLoad = false;
				pendingMediaIDs.add(sidebarMedia);
				mediaRefresh.request();
			}
		},
		(error) => {
			if (version !== sidebarLoadVersion) return;
			sidebarLoadPending = false;
			refreshAfterSidebarLoad = false;
			handleError(error);
		},
	);
}

function getRelativeCreated(msg) {
	return dayjs(new Date(msg.Created)).fromNow();
}

function getAbsoluteCreated(msg) {
	return dayjs(new Date(msg.Created)).format("ddd, D MMM YYYY, h:mm a");
}

function isActive(id) {
	return message.value && message.value.ID === id;
}

function scrollSidebarToCurrent() {
	const cont = document.getElementById("SMSList");
	if (!cont) return;
	const c = cont.querySelector(".active");
	if (c) {
		const outer = cont.getBoundingClientRect();
		const li = c.getBoundingClientRect();
		if (outer.top > li.top || outer.bottom < li.bottom) {
			c.scrollIntoView({ behavior: "smooth", block: "center", inline: "nearest" });
		}
	}
}

function deleteMessage() {
	const id = message.value.ID;
	const goToID = nextID.value ? nextID.value : previousID.value;
	del(resolve(`/api/v1/sms/message/${id}`), {}, () => {
		if (goToID) return router.push(`/sms/view/${goToID}`);
		return router.push("/sms");
	});
}

async function clearSMSBody() {
	if (!message.value?.Body || bodyPending.value) return;
	if (!window.confirm(t("Clear this message body? The record will remain. Previously saved copies are not changed.")))
		return;
	const id = message.value.ID;
	bodyPending.value = true;
	bodyNotice.value = "";
	try {
		await axios.delete(resolve(`/api/v1/sms/message/${encodeURIComponent(id)}/body`));
		if (route.params.id !== id || message.value?.ID !== id) return;
		message.value.Body = "";
		handleSMSUpdate({ ID: id, Body: "" });
		smsStore.messages = smsStore.messages.map((item) => (item.ID === id ? { ...item, Body: "" } : item));
		bodyNotice.value = "Message body cleared.";
	} catch {
		if (route.params.id === id)
			bodyNotice.value = "The update could not be confirmed. Refresh before trying again.";
	} finally {
		bodyPending.value = false;
		await nextTick();
		if (route.params.id === id) bodyNoticeRegion.value?.focus({ preventScroll: true });
	}
}

function linkify(text) {
	const escaped = text.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");
	return escaped.replace(/(https?:\/\/[^\s]+)/g, '<a href="$1" target="_blank" rel="noopener noreferrer">$1</a>');
}

const handleWSNew = (data) => {
	messagesList.value.unshift(data);
	smsStore.messages.unshift(data);
};

const handleWSDelete = (id) => {
	pendingMediaIDs.delete(id);
	failedMediaIDs.delete(id);
	mediaRefreshFailed.value = failedMediaIDs.size > 0;
	messagesList.value = messagesList.value.filter((m) => m.ID !== id);
	smsStore.messages = smsStore.messages.filter((m) => m.ID !== id);
	if (message.value && message.value.ID === id) {
		router.push("/sms");
	}
};

const handleWSTruncate = () => {
	messagesList.value = [];
	router.push("/sms");
};

function handleWSUpdate(data) {
	for (let i = 0; i < messagesList.value.length; i++) {
		if (messagesList.value[i].ID === data.ID) {
			messagesList.value[i] = { ...messagesList.value[i], ...data };
			break;
		}
	}
}

function handleSMSUpdate(data) {
	handleWSUpdate(data);
	if (message.value && message.value.ID === data.ID) message.value = { ...message.value, ...data };
	if (data?.MediaChanged && sidebarLoadPending) refreshAfterSidebarLoad = true;
	if (data?.MediaChanged && openingMessage && route.params.id === data.ID) refreshAfterMessageLoad = true;
	if (
		data?.MediaChanged &&
		(message.value?.ID === data.ID || messagesList.value.some((item) => item.ID === data.ID))
	) {
		pendingMediaIDs.add(data.ID);
		mediaRefresh.request();
	}
}

watch(route, () => {
	// The sidebar survives navigation and may contain records from any page.
	const refreshSidebar = new Set([...pendingMediaIDs, ...failedMediaIDs]);
	if (activeMediaID !== null) refreshSidebar.add(activeMediaID);
	mediaRefresh.cancel();
	pendingMediaIDs.clear();
	failedMediaIDs.clear();
	mediaRefreshFailed.value = false;
	refreshAfterMessageLoad = false;
	loadMessage();
	for (const id of refreshSidebar) {
		if (id === sidebarMedia || messagesList.value.some((item) => item.ID === id)) pendingMediaIDs.add(id);
	}
	if (pendingMediaIDs.size) mediaRefresh.request();
});

let tickIntervalId;

onMounted(() => {
	messagesList.value = [...smsStore.messages];
	if (!messagesList.value.length) {
		loadMessagesList();
	}
	loadMessage();
	tickIntervalId = setInterval(() => {
		tick.value++;
	}, 30000);
	eventBus.on("sms", handleWSNew);
	eventBus.on("sms_delete", handleWSDelete);
	eventBus.on("sms_update", handleSMSUpdate);
	eventBus.on("sms_truncate", handleWSTruncate);
});

onUnmounted(() => {
	messageLoadVersion++;
	sidebarLoadVersion++;
	mediaRefresh.dispose();
	pendingMediaIDs.clear();
	failedMediaIDs.clear();
	clearInterval(tickIntervalId);
	eventBus.off("sms", handleWSNew);
	eventBus.off("sms_delete", handleWSDelete);
	eventBus.off("sms_update", handleSMSUpdate);
	eventBus.off("sms_truncate", handleWSTruncate);
});
</script>

<template>
	<!-- tick drives relative time updates -->
	<div
		class="navbar navbar-expand-lg row flex-shrink-0 devlab-detail-navbar d-print-none"
		data-legacy-body="body-localized"
		data-legacy-detail="body-localized"
		:data-tick="tick"
	>
		<div class="col-12 col-xl-3 devlab-detail-brand pe-0">
			<DevLabBrand to="/sms" />
		</div>
		<div v-if="!errorMessage" class="col col-xl-5">
			<RouterLink
				to="/sms"
				class="btn btn-outline-light me-3 d-xl-none"
				:title="t('Return to SMS')"
				:aria-label="t('Return to SMS')"
			>
				<i class="bi bi-arrow-return-left" aria-hidden="true"></i>
				<span class="ms-2 d-none d-lg-inline">{{ t("Back") }}</span>
			</RouterLink>
			<button
				class="btn btn-outline-light me-1 me-sm-2"
				:title="t('Delete message')"
				:aria-label="t('Delete message')"
				@click="deleteMessage()"
			>
				<i class="bi bi-trash-fill me-md-2" aria-hidden="true"></i>
				<span class="d-none d-md-inline">{{ t("Delete") }}</span>
			</button>
		</div>
		<div
			v-if="!errorMessage"
			class="col-auto col-lg-4 col-xl-4 d-flex align-items-center justify-content-end gap-1"
		>
			<RouterLink
				:to="previousID ? '/sms/view/' + previousID : '/sms'"
				class="btn btn-outline-light ms-1 ms-sm-2 me-1"
				:class="previousID ? '' : 'disabled'"
				:title="t('View previous message')"
				:aria-label="t('View previous message')"
				:aria-disabled="!previousID"
				:tabindex="previousID ? undefined : -1"
			>
				<i class="bi bi-caret-left-fill" aria-hidden="true"></i>
			</RouterLink>
			<RouterLink
				:to="nextID ? '/sms/view/' + nextID : '/sms'"
				class="btn btn-outline-light"
				:class="nextID ? '' : 'disabled'"
				:title="t('View next message')"
				:aria-label="t('View next message')"
				:aria-disabled="!nextID"
				:tabindex="nextID ? undefined : -1"
			>
				<i class="bi bi-caret-right-fill" aria-hidden="true"></i>
			</RouterLink>
			<About navbar />
		</div>
	</div>

	<div
		class="row flex-fill"
		style="min-height: 0"
		data-legacy-body="body-localized"
		data-legacy-detail="body-localized"
	>
		<div class="d-none d-xl-flex col-xl-3 h-100 flex-column">
			<div class="list-group my-2">
				<RouterLink to="/sms" class="list-group-item list-group-item-action">
					<i class="bi bi-arrow-return-left me-1" aria-hidden="true"></i>
					<span class="ms-1">{{ t("Return to SMS") }}</span>
					<span
						v-if="smsStore.unread && !errorMessage"
						class="badge rounded-pill ms-1 float-end text-bg-secondary"
						:title="t('Unread messages')"
					>
						{{ formatNumber(smsStore.unread) }}
					</span>
				</RouterLink>
			</div>

			<div id="SMSList" class="flex-grow-1 overflow-y-auto px-1 me-n1">
				<template v-if="messagesList.length">
					<div class="list-group">
						<RouterLink
							v-for="msg in messagesList"
							:id="msg.ID"
							:key="'sms_' + msg.ID"
							:to="'/sms/view/' + msg.ID"
							class="row gx-1 message d-flex small list-group-item list-group-item-action message"
							:class="[msg.Read ? 'read' : '', isActive(msg.ID) ? 'active' : '']"
						>
							<div class="col overflow-x-hidden">
								<div class="text-truncate privacy small">
									<strong>{{
										msg.From ||
										t(msg.MessagingServiceSID ? "Sender not selected" : "Sender not supplied")
									}}</strong>
								</div>
							</div>
							<div class="col-auto small">
								{{ getRelativeCreated(msg) }}
							</div>
							<div class="col-12 overflow-x-hidden">
								<div class="text-truncate privacy small">{{ t("To") }}: {{ msg.To }}</div>
							</div>
							<div class="col-12 overflow-x-hidden mt-1">
								<div class="text-truncate small">
									<b>{{ msg.Body || (msg.MediaCount ? t("Media links") : t("[ no message ]")) }}</b>
								</div>
								<SMSScheduleStatus :schedule="msg.Schedule || null" />
								<SMSQueueStatus :queue="msg.Queue || null" />
							</div>
						</RouterLink>
					</div>
				</template>
			</div>
		</div>

		<div class="col-xl-9 mh-100 ps-0 ps-md-2 pe-0">
			<div class="mh-100" style="overflow-y: auto">
				<template v-if="errorMessage">
					<h3 class="text-center my-3">
						{{ typeof errorMessage === "string" ? t(errorMessage) : errorMessage }}
					</h3>
				</template>
				<template v-else-if="message">
					<div class="p-3 p-md-4">
						<table class="table table-sm table-borderless small mb-3 devlab-sms-metadata">
							<tbody>
								<tr>
									<th class="text-muted fw-normal">{{ t("Message ID") }}</th>
									<td class="font-monospace">
										<bdi dir="ltr">{{ message.ID }}</bdi>
									</td>
								</tr>
								<tr>
									<th class="text-muted fw-normal" style="width: 4rem">{{ t("From") }}</th>
									<td class="privacy">
										<bdi v-if="message.From" dir="ltr">{{ message.From }}</bdi>
										<span v-else>{{
											t(
												message.MessagingServiceSID
													? "Sender not selected"
													: "Sender not supplied",
											)
										}}</span>
									</td>
								</tr>
								<tr v-if="message.MessagingServiceSID">
									<th class="text-muted fw-normal">{{ t("Messaging Service ID") }}</th>
									<td>
										<bdi dir="ltr">{{ message.MessagingServiceSID }}</bdi>
									</td>
								</tr>
								<tr>
									<th class="text-muted fw-normal">{{ t("To") }}</th>
									<td class="privacy">
										<bdi dir="ltr">{{ message.To }}</bdi>
									</td>
								</tr>
								<tr>
									<th class="text-muted fw-normal">{{ t("Date") }}</th>
									<td>{{ getAbsoluteCreated(message) }}</td>
								</tr>
								<tr v-if="message.Schedule">
									<th class="text-muted fw-normal">{{ t("Schedule") }}</th>
									<td><SMSScheduleStatus :schedule="message.Schedule" /></td>
								</tr>
								<tr v-if="message.Queue">
									<th class="text-muted fw-normal">{{ t("SMS queue") }}</th>
									<td><SMSQueueStatus :queue="message.Queue" detailed /></td>
								</tr>
								<tr v-if="message.AccountSID">
									<th class="text-muted fw-normal">{{ t("Account") }}</th>
									<td class="text-muted font-monospace small">{{ message.AccountSID }}</td>
								</tr>
							</tbody>
						</table>

						<div v-if="message.Body" class="card">
							<div class="card-body">
								<p
									class="mb-0 privacy"
									style="white-space: pre-wrap"
									v-html="linkify(message.Body)"
								></p>
							</div>
						</div>
						<button
							v-if="message.Body"
							type="button"
							class="btn btn-sm btn-outline-secondary mt-2"
							:disabled="bodyPending"
							@click="clearSMSBody"
						>
							{{ t("Clear message body") }}
						</button>
						<p v-if="bodyNotice" ref="bodyNoticeRegion" class="small mt-2 mb-0" role="status" tabindex="-1">
							{{ t(bodyNotice) }}
						</p>
						<p v-if="mediaRefreshFailed" class="small mt-2 mb-0" role="status">
							{{ t("Media links could not be refreshed.") }}
							<button type="button" class="btn btn-sm btn-link" @click="retryMediaRefresh">
								{{ t("Try again") }}
							</button>
						</p>
						<SMSFeedback :feedback="message.Feedback || ''" />
						<SMSMediaLinks
							:urls="message.MediaURLs || []"
							:declared-types="message.DeclaredMediaContentTypes || []"
						/>
					</div>
				</template>
			</div>
		</div>
	</div>

	<AjaxLoader :loading="loading" />
</template>

<style scoped>
.devlab-sms-metadata {
	table-layout: fixed;
	overflow-wrap: anywhere;
}
</style>
