<script setup>
import { cn } from "@/lib/utils";

const props = defineProps({
	class: { type: [String, Object, Array], default: "" },
});
</script>

<template>
	<caption data-slot="table-caption" :class="cn('mt-3 text-sm text-muted-foreground', props.class)">
		<slot />
	</caption>
</template>
