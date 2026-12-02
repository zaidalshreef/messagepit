<script setup>
import { t } from "../stores/locale";

defineProps({
	loading: {
		type: Number,
		default: 0,
	},
});
</script>

<template>
	<div
		v-if="loading > 0"
		class="loader fixed inset-0 z-[70] grid place-items-center bg-background/60 backdrop-blur-[1px]"
		aria-busy="true"
	>
		<div
			class="mp-glass flex flex-col items-center gap-2 rounded-lg border border-border px-4 py-3 text-card-foreground shadow-lg"
			role="status"
		>
			<span
				class="size-6 animate-spin rounded-full border-2 border-muted-foreground/30 border-t-primary motion-reduce:animate-none"
				aria-hidden="true"
			></span>
			<span class="text-xs text-muted-foreground">{{ t("Loading…") }}</span>
		</div>
	</div>
</template>
