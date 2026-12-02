<script setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import axios from "axios";
import { SlidersHorizontal } from "lucide-vue-next";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { NativeSelect } from "@/components/ui/native-select";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle, SheetTrigger } from "@/components/ui/sheet";
import EmailSearchFilterForm from "./EmailSearchFilterForm.vue";
import SMSSearchFilterForm from "./SMSSearchFilterForm.vue";
import WebhookSearchFilterForm from "./WebhookSearchFilterForm.vue";
import { useCommon } from "../composables/useCommon";
import { buildSearchQuery, countFilters, joinSize, parseSearchQuery, splitSize } from "../composables/searchQuery";
import { t } from "../stores/locale";

const props = defineProps({
	environmentId: { type: String, required: true },
	// "messages" (email), "sms" or "webhooks"
	channel: { type: String, default: "messages" },
	query: { type: String, default: "" },
	sort: { type: String, default: "newest" },
	timezone: { type: String, default: () => Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC" },
});
const emit = defineEmits(["apply"]);

const { resolve } = useCommon();

const CHANNELS = {
	messages: {
		form: EmailSearchFilterForm,
		title: "Email filters",
		description: "Filter and narrow the email list.",
		sortLabel: "Sort emails",
		sizes: ["Largest first", "Smallest first"],
		// Facet counts describe the result set before these filters narrow it.
		facetless: { status: "", tagged: false, hasAttachment: false, tag: "" },
	},
	sms: {
		form: SMSSearchFilterForm,
		title: "SMS filters",
		description: "Filter and narrow the SMS list.",
		sortLabel: "Sort SMS",
		sizes: ["Longest first", "Shortest first"],
		facetless: { status: "", direction: "", hasMedia: false, scheduled: false },
	},
	webhooks: {
		form: WebhookSearchFilterForm,
		title: "Webhook filters",
		description: "Filter and narrow the webhook list.",
		sortLabel: "Sort webhooks",
		sizes: ["Largest first", "Smallest first"],
		facetless: { status: "", method: [] },
	},
};

const config = computed(() => CHANNELS[props.channel] || CHANNELS.messages);
const sorts = computed(() => [
	{ value: "newest", label: "Newest first" },
	{ value: "oldest", label: "Oldest first" },
	{ value: "largest", label: config.value.sizes[0] },
	{ value: "smallest", label: config.value.sizes[1] },
]);

const open = ref(false);
const facets = ref(null);
const mobile = ref(false);
const draft = ref(toDraft(parseSearchQuery("").filters));
const rest = ref([]);
let controller = null;
let media = null;

const activeCount = computed(() => countFilters(props.query, props.channel));
const sortValue = computed({
	get: () => (sorts.value.some((s) => s.value === props.sort) ? props.sort : "newest"),
	set: (value) => emit("apply", { query: props.query, sort: value }),
});

function toDraft(filters) {
	const larger = splitSize(filters.larger);
	const smaller = splitSize(filters.smaller);
	return {
		...filters,
		days: [...filters.days],
		method: [...filters.method],
		largerAmount: larger.amount,
		largerUnit: larger.unit,
		smallerAmount: smaller.amount,
		smallerUnit: smaller.unit,
	};
}

function collect() {
	const d = draft.value;
	return buildSearchQuery(
		{
			...d,
			larger: joinSize(d.largerAmount, d.largerUnit),
			smaller: joinSize(d.smallerAmount, d.smallerUnit),
		},
		rest.value,
		props.channel,
	);
}

function loadDraft() {
	const parsed = parseSearchQuery(props.query, props.channel);
	draft.value = toDraft(parsed.filters);
	rest.value = parsed.rest;
}

function facetQuery() {
	const { filters, rest: others } = parseSearchQuery(props.query, props.channel);
	return buildSearchQuery({ ...filters, ...config.value.facetless }, others, props.channel);
}

function abortFacets() {
	if (controller) controller.abort();
	controller = null;
}

function loadFacets() {
	abortFacets();
	facets.value = null;
	controller = new AbortController();
	const url = resolve(`/api/v1/environments/${encodeURIComponent(props.environmentId)}/${props.channel}/facets`);
	axios
		.get(url, { params: { query: facetQuery(), timezone: props.timezone }, signal: controller.signal })
		.then((response) => {
			facets.value = response.data;
		})
		.catch(() => {
			// Facets are optional suggestions; the filters still work without them.
		});
}

watch(open, (isOpen) => {
	if (isOpen) {
		loadDraft();
		loadFacets();
	} else {
		abortFacets();
	}
});

watch(
	() => props.channel,
	() => {
		open.value = false;
	},
);

function apply() {
	emit("apply", { query: collect(), sort: sortValue.value });
	open.value = false;
}

function clear() {
	emit("apply", { query: "", sort: sortValue.value });
	open.value = false;
}

function syncMedia() {
	mobile.value = media.matches;
}

onMounted(() => {
	media = window.matchMedia("(max-width: 639px)");
	syncMedia();
	media.addEventListener("change", syncMedia);
});

onBeforeUnmount(() => {
	abortFacets();
	if (media) media.removeEventListener("change", syncMedia);
});
</script>

<template>
	<div class="inline-flex items-center gap-2" :data-capture-filters="channel">
		<Sheet v-if="mobile" v-model:open="open">
			<SheetTrigger as-child>
				<Button type="button" variant="outline" size="sm" :aria-expanded="open" aria-haspopup="dialog">
					<SlidersHorizontal class="size-4 shrink-0" aria-hidden="true" />
					{{ t("Filters") }}
					<Badge v-if="activeCount" class="px-1.5 py-0">{{ activeCount }}</Badge>
				</Button>
			</SheetTrigger>
			<SheetContent side="bottom" class="max-h-[90vh] gap-0 rounded-t-xl p-0">
				<SheetHeader class="p-4 pe-12">
					<SheetTitle>{{ t(config.title) }}</SheetTitle>
					<SheetDescription class="sr-only">{{ t(config.description) }}</SheetDescription>
				</SheetHeader>
				<component
					:is="config.form"
					v-model:draft="draft"
					:facets="facets"
					:timezone="timezone"
					@apply="apply"
					@clear="clear"
				/>
			</SheetContent>
		</Sheet>
		<Popover v-else v-model:open="open">
			<PopoverTrigger as-child>
				<Button type="button" variant="outline" size="sm" :aria-expanded="open" aria-haspopup="dialog">
					<SlidersHorizontal class="size-4 shrink-0" aria-hidden="true" />
					{{ t("Filters") }}
					<Badge v-if="activeCount" class="px-1.5 py-0">{{ activeCount }}</Badge>
				</Button>
			</PopoverTrigger>
			<PopoverContent
				align="start"
				:aria-label="t(config.title)"
				class="flex max-h-[min(80vh,42rem)] w-[min(92vw,36rem)] flex-col overflow-hidden p-0"
			>
				<component
					:is="config.form"
					v-model:draft="draft"
					:facets="facets"
					:timezone="timezone"
					@apply="apply"
					@clear="clear"
				/>
			</PopoverContent>
		</Popover>

		<NativeSelect v-model="sortValue" class="w-auto min-w-36" :aria-label="t(config.sortLabel)">
			<option v-for="s in sorts" :key="s.value" :value="s.value">{{ t(s.label) }}</option>
		</NativeSelect>
	</div>
</template>
