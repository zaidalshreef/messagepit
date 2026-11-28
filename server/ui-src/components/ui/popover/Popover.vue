<script setup>
import { PopoverRoot, useForwardPropsEmits } from "reka-ui";

const props = defineProps({
	open: { type: Boolean, default: undefined },
	defaultOpen: { type: Boolean, default: undefined },
	modal: { type: Boolean, default: undefined },
});
const emits = defineEmits(["update:open"]);

const forwarded = useForwardPropsEmits(props, emits);
</script>

<template>
	<PopoverRoot data-slot="popover" v-bind="forwarded">
		<slot />
	</PopoverRoot>
</template>
