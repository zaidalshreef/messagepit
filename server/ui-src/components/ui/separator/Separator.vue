<script setup>
import { Separator } from "reka-ui";
import { cn } from "@/lib/utils";

const props = defineProps({
	orientation: { type: String, default: "horizontal" },
	decorative: { type: Boolean, default: true },
	class: { type: [String, Object, Array], default: "" },
});
</script>

<template>
	<Separator
		:orientation="orientation"
		:decorative="decorative"
		:class="cn('shrink-0 bg-border', orientation === 'horizontal' ? 'h-px w-full' : 'h-full w-px', props.class)"
	/>
</template>
