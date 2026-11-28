<script setup>
import { computed } from "vue";
import { DialogTitle, useForwardProps } from "reka-ui";
import { cn } from "@/lib/utils";

const props = defineProps({
	asChild: { type: Boolean, default: undefined },
	as: { type: [String, Object], default: undefined },
	class: { type: [String, Object, Array], default: "" },
});

const delegatedProps = computed(() => {
	const delegated = { ...props };
	delete delegated.class;
	return delegated;
});

const forwarded = useForwardProps(delegatedProps);
</script>

<template>
	<DialogTitle
		data-slot="dialog-title"
		v-bind="forwarded"
		:class="cn('text-base font-semibold leading-none tracking-tight text-foreground', props.class)"
	>
		<slot />
	</DialogTitle>
</template>
