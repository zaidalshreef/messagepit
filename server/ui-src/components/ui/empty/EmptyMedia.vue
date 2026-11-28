<script setup>
import { cn } from "@/lib/utils";

const props = defineProps({
	class: { type: [String, Object, Array], default: "" },
});
</script>

<template>
	<div
		data-slot="empty-media"
		:class="
			cn(
				'grid size-12 place-items-center rounded-xl bg-primary/10 text-[var(--primary)] text-xl [&_svg]:size-6',
				props.class,
			)
		"
	>
		<slot />
	</div>
</template>
