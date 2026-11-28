<script setup>
import { cn } from "@/lib/utils";

const props = defineProps({
	class: { type: [String, Object, Array], default: "" },
});
</script>

<template>
	<div data-slot="empty-content" :class="cn('flex flex-col items-center gap-2', props.class)">
		<slot />
	</div>
</template>
