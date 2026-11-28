<script setup>
import Tooltip from "./Tooltip.vue";
import TooltipTrigger from "./TooltipTrigger.vue";
import TooltipContent from "./TooltipContent.vue";

defineProps({
	content: { type: String, default: "" },
	side: { type: String, default: "top" },
	align: { type: String, default: "center" },
	delayDuration: { type: Number, default: 300 },
});
</script>

<template>
	<Tooltip v-if="content" :delay-duration="delayDuration">
		<TooltipTrigger as-child>
			<slot />
		</TooltipTrigger>
		<TooltipContent :side="side" :align="align">
			{{ content }}
		</TooltipContent>
	</Tooltip>
	<slot v-else />
</template>
