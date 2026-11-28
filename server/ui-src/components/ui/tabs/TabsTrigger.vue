<script setup>
import { computed, inject, ref } from "vue";
import { TabsTrigger, useForwardProps } from "reka-ui";
import { cn } from "@/lib/utils";
import { TABS_VARIANT_KEY } from "./context";

const props = defineProps({
	value: { type: [String, Number], required: true },
	disabled: { type: Boolean, default: undefined },
	asChild: { type: Boolean, default: undefined },
	as: { type: [String, Object], default: undefined },
	class: { type: [String, Object, Array], default: "" },
});

const variant = inject(TABS_VARIANT_KEY, ref("default"));

const delegatedProps = computed(() => {
	const delegated = { ...props };
	delete delegated.class;
	return delegated;
});

const forwarded = useForwardProps(delegatedProps);

const base =
	"inline-flex shrink-0 items-center justify-center gap-1.5 whitespace-nowrap text-sm font-medium outline-none transition-[color,background-color,box-shadow] duration-150 ease-out focus-visible:ring-2 focus-visible:ring-ring/60 disabled:pointer-events-none disabled:opacity-50 [&_svg]:pointer-events-none [&_svg]:size-4 [&_svg]:shrink-0";

const variantClass = computed(() =>
	variant.value === "line"
		? "relative h-9 px-0.5 text-muted-foreground hover:text-foreground data-[state=active]:text-foreground after:absolute after:inset-x-0 after:-bottom-px after:h-0.5 after:rounded-full after:bg-primary after:opacity-0 data-[state=active]:after:opacity-100 after:transition-opacity focus-visible:rounded-sm"
		: "h-7 rounded-sm px-2.5 text-xs data-[state=active]:bg-background data-[state=active]:text-foreground data-[state=active]:shadow-xs",
);
</script>

<template>
	<TabsTrigger data-slot="tabs-trigger" v-bind="forwarded" :class="cn(base, variantClass, props.class)">
		<slot />
	</TabsTrigger>
</template>
