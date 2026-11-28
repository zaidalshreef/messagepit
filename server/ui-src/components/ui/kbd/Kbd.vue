<script setup>
import { cn } from "@/lib/utils";

const props = defineProps({
	class: { type: [String, Object, Array], default: "" },
});
</script>

<template>
	<kbd
		data-slot="kbd"
		:class="
			cn(
				'inline-flex h-5 min-w-5 items-center justify-center rounded border border-border bg-muted px-1 font-mono text-[11px] text-muted-foreground',
				props.class,
			)
		"
	>
		<slot />
	</kbd>
</template>
