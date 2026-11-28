<script setup>
import { computed } from "vue";
import { X } from "lucide-vue-next";
import { DialogClose, DialogContent, DialogOverlay, DialogPortal, useForwardPropsEmits } from "reka-ui";
import { cn } from "@/lib/utils";

const props = defineProps({
	forceMount: { type: Boolean, default: undefined },
	disableOutsidePointerEvents: { type: Boolean, default: undefined },
	asChild: { type: Boolean, default: undefined },
	as: { type: [String, Object], default: undefined },
	closeLabel: { type: String, default: "Close" },
	class: { type: [String, Object, Array], default: "" },
	side: { type: String, default: "right" },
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
	delete delegated.closeLabel;
	delete delegated.side;
	return delegated;
});

const forwarded = useForwardPropsEmits(delegatedProps, emits);

const sideClasses = {
	right: "inset-y-0 right-0 h-full w-full sm:max-w-md border-s data-[state=open]:slide-in-from-right data-[state=closed]:slide-out-to-right",
	left: "inset-y-0 left-0 h-full w-full sm:max-w-md border-e data-[state=open]:slide-in-from-left data-[state=closed]:slide-out-to-left",
	top: "inset-x-0 top-0 w-full border-b data-[state=open]:slide-in-from-top data-[state=closed]:slide-out-to-top",
	bottom: "inset-x-0 bottom-0 w-full border-t data-[state=open]:slide-in-from-bottom data-[state=closed]:slide-out-to-bottom",
};
</script>

<template>
	<DialogPortal>
		<DialogOverlay
			data-slot="sheet-overlay"
			class="fixed inset-0 z-50 bg-black/50 backdrop-blur-[2px] data-[state=open]:animate-in data-[state=open]:fade-in-0 data-[state=closed]:animate-out data-[state=closed]:fade-out-0 motion-reduce:animate-none"
		/>
		<DialogContent
			data-slot="sheet-content"
			v-bind="forwarded"
			:class="
				cn(
					'fixed z-50 flex flex-col gap-4 border-border bg-card p-5 text-card-foreground shadow-2xl outline-none data-[state=open]:animate-in data-[state=closed]:animate-out data-[state=open]:duration-300 data-[state=closed]:duration-200 motion-reduce:animate-none',
					sideClasses[side] ?? sideClasses.right,
					props.class,
				)
			"
		>
			<slot />
			<DialogClose
				data-slot="sheet-close-button"
				:aria-label="closeLabel"
				class="absolute end-3 top-3 grid size-7 place-items-center rounded-md text-muted-foreground transition-[color,background-color] duration-150 hover:bg-accent hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:pointer-events-none [&_svg]:size-4"
			>
				<X aria-hidden="true" />
			</DialogClose>
		</DialogContent>
	</DialogPortal>
</template>
