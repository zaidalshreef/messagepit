<script setup>
import { cn } from "@/lib/utils";

const props = defineProps({
	class: { type: [String, Object, Array], default: "" },
});
</script>

<template>
	<div
		data-slot="card"
		:class="
			cn(
				'flex flex-col gap-4 rounded-xl border border-border bg-card text-card-foreground shadow-sm',
				props.class,
			)
		"
	>
		<slot />
	</div>
</template>
