<script setup>
import { cn } from "@/lib/utils";

const props = defineProps({
	class: { type: [String, Object, Array], default: "" },
});
</script>

<template>
	<tr
		data-slot="table-row"
		:class="
			cn('border-b border-border transition-colors hover:bg-muted/50 data-[state=selected]:bg-muted', props.class)
		"
	>
		<slot />
	</tr>
</template>
