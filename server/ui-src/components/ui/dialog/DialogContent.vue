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

	return delegated;
});

const forwarded = useForwardPropsEmits(delegatedProps, emits);
</script>

<template>
	<DialogPortal>
		<DialogOverlay
			data-slot="dialog-overlay"
			class="fixed inset-0 z-50 bg-black/50 backdrop-blur-[2px] data-[state=open]:animate-in data-[state=open]:fade-in-0 data-[state=closed]:animate-out data-[state=closed]:fade-out-0 motion-reduce:animate-none"
		/>
		<DialogContent
			data-slot="dialog-content"
			v-bind="forwarded"
			:class="
				cn(
					'fixed left-1/2 top-1/2 z-50 grid w-[calc(100%-2rem)] max-w-lg -translate-x-1/2 -translate-y-1/2 gap-4 rounded-xl border border-border bg-card p-5 text-card-foreground shadow-2xl outline-none data-[state=open]:animate-in data-[state=open]:fade-in-0 data-[state=open]:zoom-in-95 data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=closed]:zoom-out-95 duration-200 motion-reduce:animate-none',
					props.class,
				)
			"
		>
			<slot />
			<DialogClose
				data-slot="dialog-close-button"
				:aria-label="closeLabel"
				class="absolute end-3 top-3 grid size-7 place-items-center rounded-md text-muted-foreground transition-[color,background-color] duration-150 hover:bg-accent hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:pointer-events-none [&_svg]:size-4"
			>
				<X aria-hidden="true" />
			</DialogClose>
		</DialogContent>
	</DialogPortal>
</template>
