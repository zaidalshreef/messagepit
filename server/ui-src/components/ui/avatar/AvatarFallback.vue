<script setup>
import { computed } from "vue";
import { AvatarFallback, useForwardProps } from "reka-ui";
import { cn } from "@/lib/utils";

const props = defineProps({
	delayMs: { type: Number, default: undefined },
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
	<AvatarFallback
		data-slot="avatar-fallback"
		v-bind="forwarded"
		:class="
			cn(
				'flex size-full items-center justify-center rounded-full bg-brand-human/25 text-xs font-semibold text-foreground',
				props.class,
			)
		"
	>
		<slot />
	</AvatarFallback>
</template>
