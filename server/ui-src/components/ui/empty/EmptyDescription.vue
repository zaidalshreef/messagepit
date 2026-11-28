<script setup>
import { cn } from "@/lib/utils";

const props = defineProps({
	class: { type: [String, Object, Array], default: "" },
});
</script>

<template>
	<p data-slot="empty-description" :class="cn('max-w-sm text-sm text-muted-foreground', props.class)">
		<slot />
	</p>
</template>
