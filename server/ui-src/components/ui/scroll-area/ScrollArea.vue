<script setup>
import { ScrollAreaCorner, ScrollAreaRoot, ScrollAreaViewport } from "reka-ui";
import { cn } from "@/lib/utils";
import ScrollBar from "./ScrollBar.vue";

const props = defineProps({
	class: { type: [String, Object, Array], default: "" },
	dir: { type: String, default: undefined },
});
</script>

<template>
	<ScrollAreaRoot :dir="dir" :class="cn('relative overflow-hidden', props.class)">
		<ScrollAreaViewport class="size-full rounded-[inherit]">
			<slot />
		</ScrollAreaViewport>
		<ScrollBar />
		<ScrollAreaCorner />
	</ScrollAreaRoot>
</template>
