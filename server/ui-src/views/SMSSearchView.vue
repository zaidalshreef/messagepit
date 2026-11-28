<script setup>
import AppLayout from "../components/AppLayout.vue";
import ListMessages from "../components/ListMessages.vue";
import Pagination from "../components/NavPagination.vue";
import { useCommon } from "../composables/useCommon";
import { pagination } from "../stores/pagination";
import { t } from "../stores/locale";
import { computed, inject, onMounted, onUnmounted, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";

const route = useRoute();
const router = useRouter();
const sharedAuth = document.getElementById("app")?.dataset.sharedAuth === "true";
const eventBus = inject("eventBus");

const { loading, resolve, formatNumber, get, getSearch, getPaginationParams } = useCommon();

const search = ref("");
const results = ref([]);
const total = ref(0);

const normalizedMessages = computed(() =>
	results.value.map((msg) => ({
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

function doSearch() {
	const q = getSearch();
	if (!q) {
		router.push("/sms");
		return;
	}
	search.value = q;

	const p = getPaginationParams();
	if (p?.start) {
		pagination.start = p.start;
	} else {
		pagination.start = 0;
	}
	if (p?.limit) {
		pagination.limit = p.limit;
	}

	get(resolve("/api/v1/sms/search"), { query: q, start: pagination.start, limit: pagination.limit }, (response) => {
		results.value = response.data.messages || [];
		total.value = response.data.total;
		pagination.start = response.data.start;
	});
}

function submitSearch(e) {
	e.preventDefault();
	if (search.value.trim()) {
		router.push("/sms/search?q=" + encodeURIComponent(search.value.trim()));
	} else {
		router.push("/sms");
	}
}

function resetSearch() {
	router.push("/sms");
}

function handleWSDelete(id) {
	results.value = results.value.filter((m) => m.ID !== id);
}

function handleWSTruncate() {
	router.push("/sms");
}

watch(
	() => route.fullPath,
	() => doSearch(),
);

onMounted(() => {
	doSearch();
	eventBus.on("sms_delete", handleWSDelete);
	eventBus.on("sms_update", doSearch);
	eventBus.on("sms_truncate", handleWSTruncate);
});

onUnmounted(() => {
	eventBus.off("sms_delete", handleWSDelete);
	eventBus.off("sms_update", doSearch);
	eventBus.off("sms_truncate", handleWSTruncate);
});
</script>

<template>
	<AppLayout
		active-tab="sms"
		offcanvas-id="smsSearchOffcanvas"
		:offcanvas-title="t('SMS Search')"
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
				<RouterLink to="/sms" class="list-group-item list-group-item-action">
					<i class="bi bi-arrow-left me-1"></i>
					{{ t("All SMS") }}
				</RouterLink>
				<div v-if="total" class="list-group-item disabled small text-muted">
					{{
						total === 1
							? t("{count} result", { count: formatNumber(total) })
							: t("{count} results", { count: formatNumber(total) })
					}}
				</div>
			</div>
		</template>

		<div id="message-page" class="flex-grow-1 overflow-y-auto">
			<template v-if="!loading && !normalizedMessages.length">
				<p class="text-center text-muted mt-5" data-legacy-body="body-localized">
					{{ t("No results for") }} <code dir="ltr">{{ search }}</code>
				</p>
			</template>
			<template v-else>
				<ListMessages
					:loading-messages="loading"
					:messages="normalizedMessages"
					route-base="/sms/view/"
					empty-text="No SMS messages"
				/>
			</template>
		</div>
		<Pagination :total="total" :count="results.length" />
	</AppLayout>
</template>
