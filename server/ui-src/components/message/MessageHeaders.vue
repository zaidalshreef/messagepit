<script setup>
import { ref, computed, onMounted } from "vue";
import { Input } from "@/components/ui/input";
import { useCommon } from "../../composables/useCommon";
import { t } from "../../stores/locale";

const props = defineProps({
	message: {
		type: Object,
		required: true,
	},
});

const { get, resolve } = useCommon();

const headers = ref(false);
const filter = ref("");

const filteredHeaders = computed(() => {
	if (filter.value === "") {
		return headers.value;
	}
	const searchWords = filter.value
		.toLowerCase()
		.split(/\s+/)
		.filter((x) => x.length > 0);

	const filtered = {};
	for (const k in headers.value) {
		const values = headers.value[k];
		const kLower = k.toLowerCase();
		if (searchWords.every((w) => kLower.includes(w))) {
			filtered[k] = values;
		} else {
			const matchingValues = values.filter((v) => {
				const vLower = v.toLowerCase();
				return searchWords.every((w) => vLower.includes(w));
			});
			if (matchingValues.length > 0) {
				filtered[k] = matchingValues;
			}
		}
	}

	return filtered;
});

function highlight(text) {
	const escaped = text.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
	if (!filter.value || filter.value.trim() === "") {
		return escaped;
	}
	const words = filter.value
		.trim()
		.split(/\s+/)
		.filter((w) => w.length > 0)
		.map((w) => w.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"));
	const regex = new RegExp(words.join("|"), "gi");
	return escaped.replace(regex, "<mark>$&</mark>");
}

onMounted(() => {
	const uri = resolve("/api/v1/message/" + props.message.ID + "/headers");
	get(uri, false, (response) => {
		headers.value = response.data;
	});
});
</script>

<template v-if="headers">
	<div class="mb-3 max-w-xl">
		<Input
			v-model.trim="filter"
			type="search"
			:placeholder="t('Filter headers')"
			:aria-label="t('Filter headers')"
		/>
	</div>
	<div v-if="Object.keys(filteredHeaders).length > 0" class="space-y-0 text-sm">
		<div
			v-for="(values, k) in filteredHeaders"
			:key="'headers_' + k"
			class="grid gap-1 border-b border-border py-2 last:border-b-0 sm:grid-cols-[minmax(8rem,12rem)_1fr]"
		>
			<div class="min-w-0">
				<!-- eslint-disable-next-line vue/no-v-html -->
				<strong class="break-all font-mono text-xs" v-html="highlight(k)"></strong>
			</div>
			<div class="min-w-0 text-muted-foreground">
				<!-- eslint-disable-next-line vue/no-v-html -->
				<div
					v-for="(x, i) in values"
					:key="'line_' + i"
					class="mb-1 break-all font-mono text-xs last:mb-0"
					v-html="highlight(x)"
				></div>
			</div>
		</div>
	</div>
	<p v-else class="text-sm text-muted-foreground">{{ t("No matching headers.") }}</p>
</template>
