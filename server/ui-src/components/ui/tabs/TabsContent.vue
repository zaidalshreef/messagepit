<script setup>
import { computed } from "vue";
import { TabsContent, useForwardProps } from "reka-ui";
import { cn } from "@/lib/utils";

const props = defineProps({
	value: { type: [String, Number], required: true },
	forceMount: { type: Boolean, default: undefined },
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
	<TabsContent
		data-slot="tabs-content"
		v-bind="forwarded"
		:class="
			cn(
				'outline-none data-[state=active]:animate-in data-[state=active]:fade-in-0 duration-150 motion-reduce:animate-none',
				props.class,
			)
		"
	>
		<slot />
	</TabsContent>
</template>
