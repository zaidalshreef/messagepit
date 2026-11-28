<script setup>
import { cn } from "@/lib/utils";

const props = defineProps({
	class: { type: [String, Object, Array], default: "" },
});
</script>

<template>
	<div
		data-slot="empty"
		:class="
			cn(
				'flex flex-col items-center justify-center gap-3 rounded-lg border border-dashed border-border p-8 text-center',
				props.class,
			)
		"
	>
		<slot />
	</div>
</template>
