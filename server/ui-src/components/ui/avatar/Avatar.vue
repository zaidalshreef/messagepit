<script setup>
import { computed } from "vue";
import { AvatarRoot, useForwardProps } from "reka-ui";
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
	<AvatarRoot
		data-slot="avatar"
		v-bind="forwarded"
		:class="cn('relative flex size-8 shrink-0 overflow-hidden rounded-full', props.class)"
	>
		<slot />
	</AvatarRoot>
</template>
