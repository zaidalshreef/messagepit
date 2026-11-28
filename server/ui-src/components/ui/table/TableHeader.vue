<script setup>
import { cn } from "@/lib/utils";

const props = defineProps({
	class: { type: [String, Object, Array], default: "" },
});
</script>

<template>
	<thead data-slot="table-header" :class="cn('[&_tr]:border-b', props.class)">
		<slot />
	</thead>
</template>
