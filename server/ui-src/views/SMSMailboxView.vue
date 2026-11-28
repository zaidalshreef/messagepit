<script setup>
import AppLayout from "../components/AppLayout.vue";
import ListMessages from "../components/ListMessages.vue";
import Pagination from "../components/NavPagination.vue";
import { createCoalescedRefresh } from "../composables/coalescedRefresh";
import { useCommon } from "../composables/useCommon";
import { pagination } from "../stores/pagination";
import { smsStore } from "../stores/sms";
import { t } from "../stores/locale";
import { computed, inject, onMounted, onUnmounted, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";
import axios from "axios";

const route = useRoute();
const router = useRouter();
const eventBus = inject("eventBus");
const sharedAuth = document.getElementById("app")?.dataset.sharedAuth === "true";

const { loading, resolve, formatNumber, get, put, del, getPaginationParams, handleError } = useCommon();

const search = ref("");
const mediaRefreshFailed = ref(false);
let listLoadVersion = 0;
let listLoadPending = false;
let refreshAfterListLoad = false;

const mediaRefresh = createCoalescedRefresh(async (signal) => {
	const page = route.fullPath;
	const start = pagination.start;
	const limit = pagination.limit;
	try {
		const response = await axios.get(resolve("/api/v1/sms/messages"), {
			params: { start, limit },
			signal,
			timeout: 10000,
		});
		if (signal.aborted || route.fullPath !== page || pagination.start !== start || pagination.limit !== limit)
			return;
		if (!Array.isArray(response.data.messages)) throw new Error("Invalid SMS list");
		const counts = new Map(response.data.messages.map((item) => [item.ID, item.MediaCount]));
		smsStore.messages = smsStore.messages.map((item) =>
			counts.has(item.ID) ? { ...item, MediaCount: counts.get(item.ID) } : item,
		);
		mediaRefreshFailed.value = false;
	} catch {
		if (!signal.aborted && route.fullPath === page) mediaRefreshFailed.value = true;
	}
});

const normalizedMessages = computed(() =>
	(smsStore.messages || []).map((msg) => ({
		ID: msg.ID,
		Read: msg.Read,
		Created: msg.Created,
		Schedule: msg.Schedule,
		Queue: msg.Queue,
		From: {
			Name: "",
			Address: msg.From || t(msg.MessagingServiceSID ? "Sender not selected" : "Sender not supplied"),
		},
		To: [{ Address: msg.To, Name: "" }],
		Subject: msg.Body || (msg.MediaCount ? `${t("Media links")} · ${msg.MediaCount}` : t("[ no message ]")),
		Snippet: msg.Body && msg.MediaCount ? `${t("Media links")} · ${msg.MediaCount}` : "",
		Tags: [],
		Attachments: 0,
		Size: msg.Body ? msg.Body.length : 0,
	})),
);

function loadSMS() {
	const version = ++listLoadVersion;
	listLoadPending = true;
	const p = getPaginationParams();
	if (p?.start) {
		pagination.start = p.start;
	} else {
		pagination.start = 0;
	}
	if (p?.limit) {
		pagination.limit = p.limit;
	}
	get(
		resolve("/api/v1/sms/messages"),
		{ start: pagination.start, limit: pagination.limit },
		(response) => {
			if (version !== listLoadVersion) return;
			listLoadPending = false;
			smsStore.total = response.data.total;
			smsStore.unread = response.data.unread;
			smsStore.messages = response.data.messages;
			pagination.start = response.data.start;
			if (refreshAfterListLoad) {
				refreshAfterListLoad = false;
				mediaRefresh.request();
			}
		},
		(error) => {
			if (version !== listLoadVersion) return;
			listLoadPending = false;
			refreshAfterListLoad = false;
			handleError(error);
		},
	);
}

function markAllRead() {
	for (const msg of smsStore.messages) {
		if (!msg.Read) {
			put(resolve(`/api/v1/sms/message/${msg.ID}/read`), {}, () => {});
			msg.Read = true;
		}
	}
	smsStore.unread = 0;
}

function deleteAll() {
	del(resolve("/api/v1/sms/messages"), {}, () => {
		smsStore.messages = [];
		smsStore.total = 0;
		smsStore.unread = 0;
		pagination.start = 0;
	});
}

function handleWSNew(data) {
	if (pagination.start === 0) {
		smsStore.messages.unshift(data);
	}
}

function handleWSDelete(id) {
	smsStore.messages = smsStore.messages.filter((m) => m.ID !== id);
}

function handleWSTruncate() {
	pagination.start = 0;
	loadSMS();
}

function handleSMSUpdate(data) {
	if (data?.MediaChanged) {
		if (listLoadPending) refreshAfterListLoad = true;
		mediaRefresh.request();
	}
}

function submitSearch(e) {
	e.preventDefault();
	if (search.value.trim()) {
		router.push("/sms/search?q=" + encodeURIComponent(search.value.trim()));
	}
}

function resetSearch() {
	search.value = "";
}

watch(
	() => route.fullPath,
	() => {
		mediaRefresh.cancel();
		mediaRefreshFailed.value = false;
		refreshAfterListLoad = false;
		loadSMS();
	},
);

onMounted(() => {
	loadSMS();
	eventBus.on("sms", handleWSNew);
	eventBus.on("sms_delete", handleWSDelete);
	eventBus.on("sms_update", handleSMSUpdate);
	eventBus.on("sms_truncate", handleWSTruncate);
});

onUnmounted(() => {
	listLoadVersion++;
	mediaRefresh.dispose();
	eventBus.off("sms", handleWSNew);
	eventBus.off("sms_delete", handleWSDelete);
	eventBus.off("sms_update", handleSMSUpdate);
	eventBus.off("sms_truncate", handleWSTruncate);
});
</script>

<template>
	<AppLayout
		active-tab="sms"
		offcanvas-id="smsOffcanvas"
		:offcanvas-title="t('SMS')"
		:secondary-route="sharedAuth"
		:loading="loading"
	>
		<template #search>
			<form class="flex-fill" data-legacy-body="body-localized" @submit="submitSearch">
				<div class="input-group flex-nowrap">
					<div class="ms-md-2 d-flex border bg-body rounded-start flex-fill position-relative">
						<input
							v-model.trim="search"
							type="text"
							class="form-control border-0"
							:aria-label="t('Search SMS')"
							:placeholder="t('Search messages')"
							dir="auto"
						/>
						<button
							v-if="search"
							type="button"
							class="btn btn-link position-absolute end-0 text-muted"
							:aria-label="t('Clear search')"
							@click="resetSearch"
						>
							<i class="bi bi-x-circle" aria-hidden="true"></i>
						</button>
					</div>
					<button class="btn btn-outline-secondary" type="submit" :aria-label="t('Search SMS')">
						<i class="bi bi-search" aria-hidden="true"></i>
					</button>
				</div>
			</form>
		</template>

		<template #sidebar>
			<div class="list-group my-2" data-legacy-body="body-localized">
				<button class="list-group-item list-group-item-action active" disabled>
					<i class="bi bi-chat-fill me-1"></i>
					{{ t("SMS") }}
					<span v-if="smsStore.unread" class="badge rounded-pill ms-1 float-end text-bg-secondary">
						{{ formatNumber(smsStore.unread) }}
					</span>
				</button>
				<button
					class="list-group-item list-group-item-action"
					:disabled="!smsStore.unread"
					@click="markAllRead"
				>
					<i class="bi bi-eye-fill me-1"></i>
					{{ t("Mark all read") }}
				</button>
				<button class="list-group-item list-group-item-action" :disabled="!smsStore.total" @click="deleteAll">
					<i class="bi bi-trash-fill me-1 text-danger"></i>
					{{ t("Delete all") }}
				</button>
			</div>
			<div v-if="smsStore.total" class="small text-muted mt-2 px-1" data-legacy-body="body-localized">
				<div class="d-flex justify-content-between border-top pt-2 pb-1">
					<span>{{ t("Total SMS") }}</span>
					<strong class="text-body">{{ formatNumber(smsStore.total) }}</strong>
				</div>
				<div class="d-flex justify-content-between pb-1">
					<span>{{ t("Unread") }}</span>
					<strong class="text-body">{{ formatNumber(smsStore.unread) }}</strong>
				</div>
			</div>
		</template>

		<div id="message-page" class="flex-grow-1 overflow-y-auto">
			<p v-if="mediaRefreshFailed" class="small m-2" role="status">
				{{ t("Media counts could not be refreshed.") }}
				<button type="button" class="btn btn-sm btn-link" @click="mediaRefresh.request()">
					{{ t("Try again") }}
				</button>
			</p>
			<ListMessages
				:loading-messages="loading"
				:messages="normalizedMessages"
				route-base="/sms/view/"
				empty-text="No SMS messages"
			/>
		</div>
		<Pagination :total="smsStore.total" :count="smsStore.messages.length" />
	</AppLayout>
</template>
