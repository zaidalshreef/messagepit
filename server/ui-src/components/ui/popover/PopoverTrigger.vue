<script setup>
import { computed } from "vue";
import { PopoverTrigger, useForwardProps } from "reka-ui";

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
	<PopoverTrigger data-slot="popover-trigger" v-bind="forwarded">
		<slot />
	</PopoverTrigger>
</template>
