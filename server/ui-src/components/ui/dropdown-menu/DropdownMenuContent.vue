<script setup>
import { computed } from "vue";
import { DropdownMenuContent, DropdownMenuPortal, useForwardPropsEmits } from "reka-ui";
import { cn } from "@/lib/utils";

const props = defineProps({
	forceMount: { type: Boolean, default: undefined },
	loop: { type: Boolean, default: undefined },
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
const emits = defineEmits(["escapeKeyDown", "pointerDownOutside", "focusOutside", "interactOutside", "closeAutoFocus"]);

const delegatedProps = computed(() => {
	const delegated = { ...props };
	delete delegated.class;
	return delegated;
});

const forwarded = useForwardPropsEmits(delegatedProps, emits);
</script>

<template>
	<DropdownMenuPortal>
		<DropdownMenuContent
			data-slot="dropdown-menu-content"
			v-bind="forwarded"
			:class="
				cn(
					'z-50 min-w-40 overflow-hidden rounded-md border border-border bg-popover p-1 text-popover-foreground shadow-lg animate-in fade-in-0 zoom-in-95 data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=closed]:zoom-out-95 data-[side=bottom]:slide-in-from-top-2 data-[side=left]:slide-in-from-right-2 data-[side=right]:slide-in-from-left-2 data-[side=top]:slide-in-from-bottom-2 motion-reduce:animate-none',
					props.class,
				)
			"
		>
			<slot />
		</DropdownMenuContent>
	</DropdownMenuPortal>
</template>
