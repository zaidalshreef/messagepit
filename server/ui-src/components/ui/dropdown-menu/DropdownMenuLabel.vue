<script setup>
import { computed } from "vue";
import { DropdownMenuLabel, useForwardProps } from "reka-ui";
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
	<DropdownMenuLabel
		data-slot="dropdown-menu-label"
		v-bind="forwarded"
		:class="cn('px-2 py-1.5 text-xs font-medium text-muted-foreground', props.class)"
	>
		<slot />
	</DropdownMenuLabel>
</template>
