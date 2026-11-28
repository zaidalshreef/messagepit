<script setup>
import { cn } from "@/lib/utils";

const props = defineProps({
	class: { type: [String, Object, Array], default: "" },
});
</script>

<template>
	<div data-slot="alert-title" :class="cn('min-h-4 font-medium leading-none tracking-tight', props.class)">
		<slot />
	</div>
</template>
