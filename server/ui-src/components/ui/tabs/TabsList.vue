<script setup>
import { computed, provide, toRef } from "vue";
import { TabsList, useForwardProps } from "reka-ui";
import { cn } from "@/lib/utils";
import { TABS_VARIANT_KEY } from "./context";

const props = defineProps({
	variant: { type: String, default: "default" },
	loop: { type: Boolean, default: undefined },
	asChild: { type: Boolean, default: undefined },
	as: { type: [String, Object], default: undefined },
	class: { type: [String, Object, Array], default: "" },
});

provide(TABS_VARIANT_KEY, toRef(props, "variant"));

const delegatedProps = computed(() => {
	const delegated = { ...props };
	delete delegated.class;
	delete delegated.variant;
	return delegated;
});

const forwarded = useForwardProps(delegatedProps);

const variantClass = computed(() =>
	props.variant === "line"
		? "flex items-center gap-4 border-b border-border overflow-x-auto"
		: "inline-flex h-8 items-center gap-1 rounded-md bg-muted p-0.5 text-muted-foreground",
);
</script>

<template>
	<TabsList data-slot="tabs-list" :data-variant="variant" v-bind="forwarded" :class="cn(variantClass, props.class)">
		<slot />
	</TabsList>
</template>
