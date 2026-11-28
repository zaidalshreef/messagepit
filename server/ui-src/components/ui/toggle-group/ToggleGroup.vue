<script setup>
import { computed } from "vue";
import { ToggleGroupRoot, useForwardPropsEmits } from "reka-ui";
import { cn } from "@/lib/utils";

const props = defineProps({
	type: { type: String, default: "single" },
	modelValue: { type: [String, Array], default: undefined },
	defaultValue: { type: [String, Array], default: undefined },
	disabled: { type: Boolean, default: undefined },
	rovingFocus: { type: Boolean, default: undefined },
	loop: { type: Boolean, default: undefined },
	orientation: { type: String, default: undefined },
	dir: { type: String, default: undefined },
	required: { type: Boolean, default: undefined },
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
	<ToggleGroupRoot
		data-slot="toggle-group"
		v-bind="forwarded"
		:class="cn('inline-flex items-center gap-0.5 rounded-md bg-muted p-0.5 text-muted-foreground', props.class)"
	>
		<slot />
	</ToggleGroupRoot>
</template>
