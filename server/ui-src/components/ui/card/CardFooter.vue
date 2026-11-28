<script setup>
import { cn } from "@/lib/utils";

const props = defineProps({
	class: { type: [String, Object, Array], default: "" },
});
</script>

<template>
	<div data-slot="card-footer" :class="cn('flex items-center px-4 pb-4', props.class)">
		<slot />
	</div>
</template>
