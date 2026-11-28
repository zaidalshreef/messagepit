<script setup>
import { computed } from "vue";
import { TabsRoot, useForwardPropsEmits } from "reka-ui";
import { cn } from "@/lib/utils";

const props = defineProps({
	modelValue: { type: [String, Number], default: undefined },
	defaultValue: { type: [String, Number], default: undefined },
	orientation: { type: String, default: undefined },
	dir: { type: String, default: undefined },
	activationMode: { type: String, default: undefined },
	asChild: { type: Boolean, default: undefined },
	as: { type: [String, Object], default: undefined },
	class: { type: [String, Object, Array], default: "" },
});
const emits = defineEmits(["update:modelValue"]);

const delegatedProps = computed(() => {
	const delegated = { ...props };
	delete delegated.class;
	return delegated;
});

const forwarded = useForwardPropsEmits(delegatedProps, emits);
</script>

<template>
	<TabsRoot data-slot="tabs" v-bind="forwarded" :class="cn('flex flex-col gap-2', props.class)">
		<slot />
	</TabsRoot>
</template>
