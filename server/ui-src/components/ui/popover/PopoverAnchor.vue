<script setup>
import { computed } from "vue";
import { PopoverAnchor, useForwardProps } from "reka-ui";

const props = defineProps({
	asChild: { type: Boolean, default: undefined },
	as: { type: [String, Object], default: undefined },
});

const delegatedProps = computed(() => {
	const delegated = { ...props };
	delete delegated.class;
	return delegated;
});

const forwarded = useForwardProps(delegatedProps);
</script>

<template>
	<PopoverAnchor data-slot="popover-anchor" v-bind="forwarded">
		<slot />
	</PopoverAnchor>
</template>
