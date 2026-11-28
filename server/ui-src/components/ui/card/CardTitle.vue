<script setup>
import { cn } from "@/lib/utils";

const props = defineProps({
	class: { type: [String, Object, Array], default: "" },
});
</script>

<template>
	<h3 data-slot="card-title" :class="cn('font-semibold leading-none tracking-tight', props.class)">
		<slot />
	</h3>
</template>
