<script setup>
import { computed } from "vue";
import { ChevronLeft, ChevronRight } from "lucide-vue-next";
import { useRoute, useRouter } from "vue-router";
import { Button } from "@/components/ui/button";
import { NativeSelect } from "@/components/ui/native-select";
import { mailbox } from "../stores/mailbox";
import { limitOptions, pagination } from "../stores/pagination";
import { useCommon } from "../composables/useCommon";

const props = defineProps({
	total: {
		type: Number,
		default: 0,
	},
	count: {
		type: Number,
		default: null,
	},
});

const route = useRoute();
const router = useRouter();
const { formatNumber } = useCommon();

const canPrev = computed(() => pagination.start > 0);

const canNext = computed(() => {
	const c = props.count !== null ? props.count : mailbox.messages.length;
	return props.total > pagination.start + c;
});

const nextMessages = computed(() => {
	let t = pagination.start + parseInt(pagination.limit, 10);
	if (t > props.total) {
		t = props.total;
	}
	return t;
});

function updateQueryParams() {
	const path = route.path;
	const p = {
		...route.query,
	};
	if (pagination.start > 0) {
		p.start = pagination.start.toString();
	} else {
		delete p.start;
	}
	if (pagination.limit !== pagination.defaultLimit) {
		p.limit = pagination.limit.toString();
	} else {
		delete p.limit;
	}
	const params = new URLSearchParams(p);
	router.push(path + "?" + params.toString());
}

function changeLimit() {
	pagination.start = 0;
	updateQueryParams();
}

function viewNext() {
	pagination.start = parseInt(pagination.start, 10) + parseInt(pagination.limit, 10);
	updateQueryParams();
}

function viewPrev() {
	let s = pagination.start - pagination.limit;
	if (s < 0) {
		s = 0;
	}
	pagination.start = s;
	updateQueryParams();
}
</script>

<template>
	<div class="flex items-center justify-center gap-2 border-t border-border py-2">
		<Button
			type="button"
			variant="outline"
			size="icon-sm"
			:disabled="!canPrev"
			:title="'View previous ' + pagination.limit + ' messages'"
			:aria-label="'View previous ' + pagination.limit + ' messages'"
			@click="viewPrev"
		>
			<ChevronLeft class="size-4 rtl:-scale-x-100" aria-hidden="true" />
		</Button>

		<small class="text-xs tabular-nums text-muted-foreground">
			<template v-if="total > 0">
				{{ formatNumber(pagination.start + 1) }}–{{ formatNumber(nextMessages) }}
				of
				{{ formatNumber(total) }}
			</template>
			<span v-else>0 of 0</span>
		</small>

		<NativeSelect
			v-model="pagination.limit"
			class="w-auto"
			:disabled="total === 0"
			title="Messages per page"
			aria-label="Messages per page"
			@change="changeLimit"
		>
			<option v-for="option in limitOptions" :key="option" :value="option">{{ option }} / page</option>
		</NativeSelect>

		<Button
			type="button"
			variant="outline"
			size="icon-sm"
			:disabled="!canNext"
			:title="'View next ' + pagination.limit + ' messages'"
			:aria-label="'View next ' + pagination.limit + ' messages'"
			@click="viewNext"
		>
			<ChevronRight class="size-4 rtl:-scale-x-100" aria-hidden="true" />
		</Button>
	</div>
</template>
