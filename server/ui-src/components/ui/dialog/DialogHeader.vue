<script setup>
import { cn } from "@/lib/utils";

const props = defineProps({
	class: { type: [String, Object, Array], default: "" },
});
</script>

<template>
	<div data-slot="dialog-header" :class="cn('flex flex-col gap-1.5 text-start', props.class)">
		<slot />
	</div>
</template>
