<script setup>
import { cn } from "@/lib/utils";

const props = defineProps({
	class: { type: [String, Object, Array], default: "" },
});
</script>

<template>
	<th
		data-slot="table-head"
		:class="cn('h-9 px-3 text-start align-middle text-xs font-medium text-muted-foreground', props.class)"
	>
		<slot />
	</th>
</template>
