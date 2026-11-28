<script setup>
import { computed } from "vue";
import { TooltipContent, TooltipPortal, useForwardPropsEmits } from "reka-ui";
import { cn } from "@/lib/utils";

const props = defineProps({
	forceMount: { type: Boolean, default: undefined },
	ariaLabel: { type: String, default: undefined },
	asChild: { type: Boolean, default: undefined },
	as: { type: [String, Object], default: undefined },
	side: { type: String, default: undefined },
	sideOffset: { type: Number, default: 4 },
	align: { type: String, default: undefined },
	alignOffset: { type: Number, default: undefined },
	avoidCollisions: { type: Boolean, default: undefined },
	collisionPadding: { type: [Number, Object], default: undefined },
	arrowPadding: { type: Number, default: undefined },
	sticky: { type: String, default: undefined },
	hideWhenDetached: { type: Boolean, default: undefined },
	class: { type: [String, Object, Array], default: "" },
});
const emits = defineEmits(["escapeKeyDown", "pointerDownOutside"]);

const delegatedProps = computed(() => {
	const delegated = { ...props };
	delete delegated.class;
	return delegated;
});

const forwarded = useForwardPropsEmits(delegatedProps, emits);
</script>

<template>
	<TooltipPortal>
		<TooltipContent
			data-slot="tooltip-content"
			v-bind="forwarded"
			:class="
				cn(
					'z-50 max-w-xs rounded-md bg-foreground px-2 py-1 text-xs text-background shadow-md animate-in fade-in-0 zoom-in-95 data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=closed]:zoom-out-95 data-[side=bottom]:slide-in-from-top-1 data-[side=left]:slide-in-from-right-1 data-[side=right]:slide-in-from-left-1 data-[side=top]:slide-in-from-bottom-1 motion-reduce:animate-none',
					props.class,
				)
			"
		>
			<slot />
		</TooltipContent>
	</TooltipPortal>
</template>
