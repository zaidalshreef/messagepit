<script setup>
import { cn } from "@/lib/utils";

const props = defineProps({
	class: { type: [String, Object, Array], default: "" },
});
</script>

<template>
	<div data-slot="alert-description" :class="cn('text-sm text-muted-foreground [&_p]:leading-relaxed', props.class)">
		<slot />
	</div>
</template>
