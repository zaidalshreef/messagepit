<script setup>
import AppLayout from "../components/AppLayout.vue";
import Pagination from "../components/NavPagination.vue";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Empty, EmptyDescription, EmptyMedia, EmptyTitle } from "@/components/ui/empty";
import { useCommon } from "../composables/useCommon";
import { canDisplayWebhookText } from "../composables/webhookText";
import { pagination } from "../stores/pagination";
import { webhooksStore } from "../stores/webhooks";
import { locale, t } from "../stores/locale";
import dayjs from "dayjs";
import relativeTime from "dayjs/plugin/relativeTime";
import "dayjs/locale/ar";
import { inject, onMounted, onUnmounted, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";

dayjs.extend(relativeTime);

const route = useRoute();
const router = useRouter();
const eventBus = inject("eventBus");
const sharedAuth = document.getElementById("app")?.dataset.sharedAuth === "true";

const { loading, resolve, formatNumber, get, del, getPaginationParams } = useCommon();

const search = ref("");
const tick = ref(0);
let tickTimer = null;

watch(
	locale,
	(value) => {
		dayjs.locale(value === "ar" ? "ar" : "en");
		tick.value++;
	},
	{ immediate: true },
);

function getRelativeCreated(msg) {
	return tick.value >= 0 ? dayjs(new Date(msg.Created)).fromNow() : "";
}

const navItemClass =
	"flex w-full items-center gap-2 rounded-md px-3 py-2 text-sm text-foreground no-underline transition-colors duration-150 hover:bg-accent hover:text-accent-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:pointer-events-none disabled:opacity-50";

function methodBadgeClass(method) {
	const map = {
		GET: "border-transparent bg-emerald-600/15 text-emerald-700 dark:text-emerald-300",
		POST: "border-transparent bg-primary/15 text-primary",
		PUT: "border-transparent bg-amber-500/15 text-amber-700 dark:text-amber-300",
		PATCH: "border-transparent bg-sky-500/15 text-sky-700 dark:text-sky-300",
		DELETE: "border-transparent bg-destructive/15 text-destructive",
		HEAD: "border-transparent bg-muted text-muted-foreground",
		OPTIONS: "border-transparent bg-muted text-muted-foreground",
	};
	return map[method] || "border-transparent bg-muted text-muted-foreground";
}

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
	tickTimer = setInterval(() => {
		tick.value++;
	}, 30000);
	eventBus.on("webhook", handleWSNew);
	eventBus.on("webhook_delete", handleWSDelete);
	eventBus.on("webhook_truncate", handleWSTruncate);
});

onUnmounted(() => {
	clearInterval(tickTimer);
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
							<i class="bi bi-x-circle" aria-hidden="true"></i>
						</Button>
					</div>
					<Button type="submit" variant="outline" size="icon" :aria-label="t('Search webhooks')">
						<i class="bi bi-search" aria-hidden="true"></i>
					</Button>
				</div>
			</form>
		</template>

		<template #sidebar>
			<nav class="my-2 grid gap-0.5" data-legacy-body="body-localized" :aria-label="t('Webhooks')">
				<button type="button" :class="[navItemClass, 'bg-accent/70 font-medium']" disabled>
					<i class="bi bi-arrow-left-right shrink-0" aria-hidden="true"></i>
					<span class="min-w-0 flex-1 truncate text-start">{{ t("Webhooks") }}</span>
					<Badge v-if="webhooksStore.unread" variant="secondary" class="ms-auto font-normal">
						{{ formatNumber(webhooksStore.unread) }}
					</Badge>
				</button>
				<button type="button" :class="navItemClass" :disabled="!webhooksStore.total" @click="deleteAll">
					<i class="bi bi-trash-fill shrink-0 text-destructive" aria-hidden="true"></i>
					{{ t("Delete all") }}
				</button>
			</nav>
		</template>

		<div id="webhook-list" class="min-h-0 flex-1 overflow-y-auto" :data-tick="tick">
			<template v-if="!webhooksStore.messages.length">
				<Empty
					class="devlab-channel-empty border-0 bg-transparent"
					role="status"
					data-legacy-body="body-localized"
				>
					<EmptyMedia>
						<i class="bi bi-arrow-left-right" aria-hidden="true"></i>
					</EmptyMedia>
					<EmptyTitle>{{ t("No webhook requests captured") }}</EmptyTitle>
					<EmptyDescription>{{ t("Captured requests will appear here.") }}</EmptyDescription>
				</Empty>
			</template>
			<nav
				v-else
				class="my-2 flex flex-col gap-0.5"
				data-legacy-body="body-localized"
				:aria-label="t('Webhooks')"
			>
				<RouterLink
					v-for="msg in webhooksStore.messages"
					:key="msg.ID"
					:to="'/webhooks/view/' + msg.ID"
					class="message relative grid gap-1 rounded-md px-3 py-2.5 text-sm transition-[background-color,color,opacity] duration-150 ease-out hover:bg-accent/60"
					:class="msg.Read ? 'read opacity-80' : 'font-medium'"
				>
					<span v-if="!msg.Read" class="sr-only">{{ t("Unread") }}.</span>
					<span
						v-if="!msg.Read"
						class="absolute start-1.5 top-3.5 size-1.5 rounded-full bg-primary"
						aria-hidden="true"
					></span>
					<div class="flex items-center gap-2 overflow-hidden ps-2.5">
						<Badge
							variant="outline"
							class="shrink-0 px-1.5 py-0 font-mono text-[0.65rem]"
							:class="methodBadgeClass(msg.Method)"
						>
							{{ msg.Method }}
						</Badge>
						<span class="min-w-0 flex-1 truncate" :class="msg.Read ? '' : 'font-semibold'">{{
							msg.Path
						}}</span>
						<span class="shrink-0 text-[0.7rem] text-muted-foreground">{{ getRelativeCreated(msg) }}</span>
					</div>
					<div class="flex gap-2 overflow-hidden ps-2.5 text-[0.7rem] text-muted-foreground">
						<span class="min-w-0 flex-1 truncate">
							<template v-if="!canDisplayWebhookText(msg.Snippet, msg.SnippetIsUTF8)">{{
								t("Preview unavailable")
							}}</template>
							<template v-else-if="msg.Snippet">{{ msg.Snippet }}</template>
							<template v-else-if="msg.ContentType">{{ msg.ContentType }}</template>
							<template v-else
								><em>{{ t("no body") }}</em></template
							>
						</span>
						<span class="shrink-0">{{ msg.SourceIP }}</span>
					</div>
				</RouterLink>
			</nav>
		</div>
		<Pagination :total="webhooksStore.total" :count="webhooksStore.messages.length" />
	</AppLayout>
</template>
