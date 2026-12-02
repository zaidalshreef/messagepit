<script setup>
import AppLayout from "../components/AppLayout.vue";
import ListMessages from "../components/ListMessages.vue";
import Pagination from "../components/NavPagination.vue";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { createCoalescedRefresh } from "../composables/coalescedRefresh";
import { useCommon } from "../composables/useCommon";
import { pagination } from "../stores/pagination";
import { smsStore } from "../stores/sms";
import { t } from "../stores/locale";
import { CircleX, Eye, MessageSquareText, Search, Trash2 } from "lucide-vue-next";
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

const navItemClass =
	"flex w-full items-center gap-2 rounded-md px-3 py-2 text-sm text-foreground no-underline transition-colors duration-150 hover:bg-accent hover:text-accent-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:pointer-events-none disabled:opacity-50";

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
			<form class="w-full" data-legacy-body="body-localized" @submit="submitSearch">
				<div class="flex items-center gap-1.5 md:ms-2">
					<div class="relative min-w-0 flex-1">
						<Input
							v-model.trim="search"
							type="text"
							class="pe-8"
							:aria-label="t('Search SMS')"
							:placeholder="t('Search messages')"
							dir="auto"
						/>
						<Button
							v-if="search"
							type="button"
							variant="ghost"
							size="icon-sm"
							class="absolute end-1 top-1/2 -translate-y-1/2 text-muted-foreground"
							:aria-label="t('Clear search')"
							@click="resetSearch"
						>
							<CircleX class="size-4" aria-hidden="true" />
						</Button>
					</div>
					<Button type="submit" variant="outline" size="icon" :aria-label="t('Search SMS')">
						<Search class="size-4" aria-hidden="true" />
					</Button>
				</div>
			</form>
		</template>

		<template #sidebar>
			<nav class="my-2 grid gap-0.5" data-legacy-body="body-localized" :aria-label="t('SMS')">
				<button type="button" :class="[navItemClass,'bg-accent/70 font-medium']" disabled>
					<MessageSquareText class="size-4 shrink-0" aria-hidden="true" />
					<span class="min-w-0 flex-1 truncate text-start">{{ t("SMS") }}</span>
					<Badge v-if="smsStore.unread" variant="secondary" class="ms-auto font-normal">
						{{ formatNumber(smsStore.unread) }}
					</Badge>
				</button>
				<button type="button" :class="navItemClass" :disabled="!smsStore.unread" @click="markAllRead">
					<Eye class="size-4 shrink-0" aria-hidden="true" />
					{{ t("Mark all read") }}
				</button>
				<button type="button" :class="navItemClass" :disabled="!smsStore.total" @click="deleteAll">
					<Trash2 class="size-4 shrink-0 text-destructive" aria-hidden="true" />
					{{ t("Delete all") }}
				</button>
			</nav>
			<div
				v-if="smsStore.total"
				class="mt-2 space-y-1 border-t border-border px-1 pt-2 text-xs text-muted-foreground"
				data-legacy-body="body-localized"
			>
				<div class="flex justify-between pb-1">
					<span>{{ t("Total SMS") }}</span>
					<strong class="text-foreground">{{ formatNumber(smsStore.total) }}</strong>
				</div>
				<div class="flex justify-between pb-1">
					<span>{{ t("Unread") }}</span>
					<strong class="text-foreground">{{ formatNumber(smsStore.unread) }}</strong>
				</div>
			</div>
		</template>

		<div id="message-page" class="min-h-0 flex-1 overflow-y-auto">
			<p v-if="mediaRefreshFailed" class="m-2 text-xs" role="status">
				{{ t("Media counts could not be refreshed.") }}
				<Button type="button" variant="link" size="sm" class="h-auto px-1" @click="mediaRefresh.request()">
					{{ t("Try again") }}
				</Button>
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
