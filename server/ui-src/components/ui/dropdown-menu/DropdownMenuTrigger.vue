<script setup>
import { computed } from "vue";
import { DropdownMenuTrigger, useForwardProps } from "reka-ui";

const props = defineProps({
	disabled: { type: Boolean, default: undefined },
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
	<DropdownMenuTrigger data-slot="dropdown-menu-trigger" v-bind="forwarded">
		<slot />
	</DropdownMenuTrigger>
</template>
