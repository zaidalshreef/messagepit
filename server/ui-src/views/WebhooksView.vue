<script setup>
import AppLayout from "../components/AppLayout.vue";
import ListWebhooks from "../components/ListWebhooks.vue";
import Pagination from "../components/NavPagination.vue";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Empty, EmptyDescription, EmptyMedia, EmptyTitle } from "@/components/ui/empty";
import { useCommon } from "../composables/useCommon";
import { pagination } from "../stores/pagination";
import { webhooksStore } from "../stores/webhooks";
import { t } from "../stores/locale";
import { ArrowLeftRight, CircleX, Search, Trash2 } from "lucide-vue-next";
import { inject, onMounted, onUnmounted, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";

const route = useRoute();
const router = useRouter();
const eventBus = inject("eventBus");
const sharedAuth = document.getElementById("app")?.dataset.sharedAuth === "true";

const { loading, resolve, formatNumber, get, del, getPaginationParams } = useCommon();

const search = ref("");

const navItemClass =
	"flex w-full items-center gap-2 rounded-md px-3 py-2 text-sm text-foreground no-underline transition-colors duration-150 hover:bg-accent hover:text-accent-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:pointer-events-none disabled:opacity-50";

function loadWebhooks() {
	const p = getPaginationParams();
	if (p?.start) {
		pagination.start = p.start;
	} else {
		pagination.start = 0;
	}
	if (p?.limit) {
		pagination.limit = p.limit;
	}
	get(resolve("/api/v1/webhooks"), { start: pagination.start, limit: pagination.limit }, (response) => {
		webhooksStore.total = response.data.total;
		webhooksStore.unread = response.data.unread;
		webhooksStore.messages = response.data.messages;
		pagination.start = response.data.start;
	});
}

function deleteAll() {
	del(resolve("/api/v1/webhooks"), {}, () => {
		webhooksStore.messages = [];
		webhooksStore.total = 0;
		webhooksStore.unread = 0;
		pagination.start = 0;
	});
}

function handleWSNew(data) {
	if (pagination.start === 0) {
		webhooksStore.messages.unshift(data);
	}
}

function handleWSDelete(id) {
	webhooksStore.messages = webhooksStore.messages.filter((m) => m.ID !== id);
}

function handleWSTruncate() {
	pagination.start = 0;
	loadWebhooks();
}

function submitSearch(e) {
	e.preventDefault();
	if (search.value.trim()) {
		router.push("/webhooks/search?q=" + encodeURIComponent(search.value.trim()));
	}
}

function resetSearch() {
	search.value = "";
}

watch(
	() => route.fullPath,
	() => loadWebhooks(),
);

onMounted(() => {
	loadWebhooks();
	eventBus.on("webhook", handleWSNew);
	eventBus.on("webhook_delete", handleWSDelete);
	eventBus.on("webhook_truncate", handleWSTruncate);
});

onUnmounted(() => {
	eventBus.off("webhook", handleWSNew);
	eventBus.off("webhook_delete", handleWSDelete);
	eventBus.off("webhook_truncate", handleWSTruncate);
});
</script>

<template>
	<AppLayout
		active-tab="webhooks"
		offcanvas-id="webhooksOffcanvas"
		:offcanvas-title="t('Webhooks')"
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
			<nav class="my-2 grid gap-0.5" data-legacy-body="body-localized" :aria-label="t('Webhooks')">
				<button type="button" :class="[navItemClass,'bg-accent/70 font-medium']" disabled>
					<ArrowLeftRight class="size-4 shrink-0" aria-hidden="true" />
					<span class="min-w-0 flex-1 truncate text-start">{{ t("Webhooks") }}</span>
					<Badge v-if="webhooksStore.unread" variant="secondary" class="ms-auto font-normal">
						{{ formatNumber(webhooksStore.unread) }}
					</Badge>
				</button>
				<button type="button" :class="navItemClass" :disabled="!webhooksStore.total" @click="deleteAll">
					<Trash2 class="size-4 shrink-0 text-destructive" aria-hidden="true" />
					{{ t("Delete all") }}
				</button>
			</nav>
		</template>

		<div id="webhook-list" class="min-h-0 flex-1 overflow-y-auto">
			<template v-if="!webhooksStore.messages.length">
				<Empty
					class="devlab-channel-empty border-0 bg-transparent"
					role="status"
					data-legacy-body="body-localized"
				>
					<EmptyMedia>
						<ArrowLeftRight class="size-5" aria-hidden="true" />
					</EmptyMedia>
					<EmptyTitle>{{ t("No webhook requests captured") }}</EmptyTitle>
					<EmptyDescription>{{ t("Captured requests will appear here.") }}</EmptyDescription>
				</Empty>
			</template>
			<ListWebhooks v-else :messages="webhooksStore.messages" />
		</div>
		<Pagination :total="webhooksStore.total" :count="webhooksStore.messages.length" />
	</AppLayout>
</template>
