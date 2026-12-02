<script setup>
import AppLayout from "../components/AppLayout.vue";
import ListWebhooks from "../components/ListWebhooks.vue";
import Pagination from "../components/NavPagination.vue";
import { Button, buttonVariants } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { cn } from "@/lib/utils";
import { useCommon } from "../composables/useCommon";
import { pagination } from "../stores/pagination";
import { t } from "../stores/locale";
import { ArrowLeft, CircleX, Search } from "lucide-vue-next";
import { inject, onMounted, onUnmounted, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";

const route = useRoute();
const router = useRouter();
const sharedAuth = document.getElementById("app")?.dataset.sharedAuth === "true";
const eventBus = inject("eventBus");

const { loading, resolve, formatNumber, get, getSearch, getPaginationParams } = useCommon();

const search = ref("");
const results = ref([]);
const total = ref(0);

function doSearch() {
	const q = getSearch();
	if (!q) {
		router.push("/webhooks");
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

	get(
		resolve("/api/v1/webhooks/search"),
		{ query: q, start: pagination.start, limit: pagination.limit },
		(response) => {
			results.value = response.data.messages || [];
			total.value = response.data.total;
			pagination.start = response.data.start;
		},
	);
}

function submitSearch(e) {
	e.preventDefault();
	if (search.value.trim()) {
		router.push("/webhooks/search?q=" + encodeURIComponent(search.value.trim()));
	} else {
		router.push("/webhooks");
	}
}

function resetSearch() {
	router.push("/webhooks");
}

function handleWSDelete(id) {
	results.value = results.value.filter((m) => m.ID !== id);
}

function handleWSTruncate() {
	router.push("/webhooks");
}

watch(
	() => route.fullPath,
	() => doSearch(),
);

onMounted(() => {
	doSearch();
	eventBus.on("webhook_delete", handleWSDelete);
	eventBus.on("webhook_truncate", handleWSTruncate);
});

onUnmounted(() => {
	eventBus.off("webhook_delete", handleWSDelete);
	eventBus.off("webhook_truncate", handleWSTruncate);
});
</script>

<template>
	<AppLayout
		active-tab="webhooks"
		offcanvas-id="webhooksSearchOffcanvas"
		:offcanvas-title="t('Webhook Search')"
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
							:aria-label="t('Search webhooks')"
							:placeholder="t('Search requests')"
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
					<Button type="submit" variant="outline" size="icon" :aria-label="t('Search webhooks')">
						<Search class="size-4" aria-hidden="true" />
					</Button>
				</div>
			</form>
		</template>

		<template #sidebar>
			<nav class="my-2 grid gap-0.5" data-legacy-body="body-localized" :aria-label="t('Webhook Search')">
				<RouterLink
					to="/webhooks"
					:class="cn(buttonVariants({ variant: 'ghost' }), 'h-auto w-full justify-start gap-2 px-3 py-2')"
				>
					<ArrowLeft class="size-4 shrink-0 rtl:-scale-x-100" aria-hidden="true" />
					{{ t("All Webhooks") }}
				</RouterLink>
				<p v-if="total" class="px-3 py-2 text-xs text-muted-foreground" role="status">
					{{
						total === 1
							? t("{count} result", { count: formatNumber(total) })
							: t("{count} results", { count: formatNumber(total) })
					}}
				</p>
			</nav>
		</template>

		<div id="webhook-list" class="min-h-0 flex-1 overflow-y-auto">
			<template v-if="!loading && !results.length">
				<p class="mt-8 px-4 text-center text-sm text-muted-foreground" data-legacy-body="body-localized">
					{{ t("No results for") }} <code dir="ltr">{{ search }}</code>
				</p>
			</template>
			<ListWebhooks v-else :messages="results" />
		</div>
		<Pagination :total="total" :count="results.length" />
	</AppLayout>
</template>
