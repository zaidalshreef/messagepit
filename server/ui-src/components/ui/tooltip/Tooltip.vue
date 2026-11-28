<script setup>
import { computed } from "vue";
import { TooltipProvider, TooltipRoot, useForwardPropsEmits } from "reka-ui";

const props = defineProps({
	open: { type: Boolean, default: undefined },
	defaultOpen: { type: Boolean, default: undefined },
	disabled: { type: Boolean, default: undefined },
	disableHoverableContent: { type: Boolean, default: undefined },
	disableClosingTrigger: { type: Boolean, default: undefined },
	ignoreNonKeyboardFocus: { type: Boolean, default: undefined },
	delayDuration: { type: Number, default: 300 },
});
const emits = defineEmits(["update:open"]);

const delegatedProps = computed(() => {
	const delegated = { ...props };
	delete delegated.delayDuration;
	return delegated;
});

const forwarded = useForwardPropsEmits(delegatedProps, emits);
</script>

<template>
	<TooltipProvider :delay-duration="delayDuration">
		<TooltipRoot data-slot="tooltip" v-bind="forwarded">
			<slot />
		</TooltipRoot>
	</TooltipProvider>
</template>
