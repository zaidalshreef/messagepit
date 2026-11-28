<script setup>
import { computed } from "vue";
import { PopoverContent, PopoverPortal, useForwardPropsEmits } from "reka-ui";
import { cn } from "@/lib/utils";

// The root is a portal, so attributes such as aria-label must reach the content element explicitly.
defineOptions({ inheritAttrs: false });

const props = defineProps({
	forceMount: { type: Boolean, default: undefined },
	asChild: { type: Boolean, default: undefined },
	as: { type: [String, Object], default: undefined },
	side: { type: String, default: undefined },
	sideOffset: { type: Number, default: 6 },
	align: { type: String, default: "start" },
	alignOffset: { type: Number, default: undefined },
	avoidCollisions: { type: Boolean, default: undefined },
	collisionPadding: { type: [Number, Object], default: 8 },
	arrowPadding: { type: Number, default: undefined },
	sticky: { type: String, default: undefined },
	hideWhenDetached: { type: Boolean, default: undefined },
	class: { type: [String, Object, Array], default: "" },
});
const emits = defineEmits([
	"escapeKeyDown",
	"pointerDownOutside",
	"focusOutside",
	"interactOutside",
	"openAutoFocus",
	"closeAutoFocus",
]);

const delegatedProps = computed(() => {
	const delegated = { ...props };
	delete delegated.class;
	return delegated;
});

const forwarded = useForwardPropsEmits(delegatedProps, emits);
</script>

<template>
	<PopoverPortal>
		<PopoverContent
			data-slot="popover-content"
			v-bind="{ ...forwarded, ...$attrs }"
			:class="
				cn(
					'z-50 rounded-lg border border-border bg-popover p-4 text-popover-foreground shadow-xl outline-none data-[state=open]:animate-in data-[state=open]:fade-in-0 data-[state=open]:zoom-in-95 motion-reduce:animate-none',
					props.class,
				)
			"
		>
			<slot />
		</PopoverContent>
	</PopoverPortal>
</template>
