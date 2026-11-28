<script setup>
import { cn } from "@/lib/utils";

const props = defineProps({
	class: { type: [String, Object, Array], default: "" },
});
</script>

<template>
	<h3 data-slot="empty-title" :class="cn('text-sm font-semibold', props.class)">
		<slot />
	</h3>
</template>
