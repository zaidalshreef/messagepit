<script setup>
import { cn } from "@/lib/utils";

const props = defineProps({
	class: { type: [String, Object, Array], default: "" },
});
</script>

<template>
	<td data-slot="table-cell" :class="cn('px-3 py-2 align-middle text-sm', props.class)">
		<slot />
	</td>
</template>
