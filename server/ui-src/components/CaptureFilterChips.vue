<script setup>
import { computed } from "vue";
import { X } from "lucide-vue-next";
import { chipText, describeFilters, removeFilter } from "../composables/searchQuery";
import { t } from "../stores/locale";

const props = defineProps({
	query: { type: String, default: "" },
	// "messages" (email), "sms" or "webhooks"
	channel: { type: String, default: "messages" },
});
const emit = defineEmits(["apply"]);

const chips = computed(() =>
	describeFilters(props.query, props.channel).map((chip) => ({ ...chip, text: chipText(chip, t) })),
);
</script>

<template>
	<div v-if="chips.length" class="flex flex-wrap items-center gap-2" role="list" :aria-label="t('Active filters')">
		<span
			v-for="chip in chips"
			:key="chip.id"
			role="listitem"
			class="mp-fade inline-flex max-w-full items-center gap-1 rounded-full border border-border bg-muted/50 py-0.5 ps-2.5 pe-1 text-xs text-foreground"
		>
			<bdi class="truncate">{{ chip.text }}</bdi>
			<button
				type="button"
				:aria-label="t('Remove filter: {label}', { label: chip.text })"
				class="grid size-4 shrink-0 place-items-center rounded-full text-muted-foreground transition-[color,background-color] duration-150 hover:bg-accent hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
				@click="emit('apply', removeFilter(query, chip.id, channel))"
			>
				<X class="size-3" aria-hidden="true" />
			</button>
		</span>
		<button
			v-if="chips.length > 1"
			type="button"
			class="rounded text-xs text-muted-foreground underline-offset-4 transition-colors duration-150 hover:text-foreground hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
			@click="emit('apply', '')"
		>
			{{ t("Clear all") }}
		</button>
	</div>
</template>
