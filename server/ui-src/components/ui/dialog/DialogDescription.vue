<script setup>
import { computed } from "vue";
import { DialogDescription, useForwardProps } from "reka-ui";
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
	<DialogDescription
		data-slot="dialog-description"
		v-bind="forwarded"
		:class="cn('text-sm text-muted-foreground', props.class)"
	>
		<slot />
	</DialogDescription>
</template>
