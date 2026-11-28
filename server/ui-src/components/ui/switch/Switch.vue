<script setup>
import { computed } from "vue";
import { SwitchRoot, SwitchThumb, useForwardPropsEmits } from "reka-ui";
import { cn } from "@/lib/utils";

const props = defineProps({
	modelValue: { type: Boolean, default: undefined },
	defaultValue: { type: Boolean, default: undefined },
	disabled: { type: Boolean, default: undefined },
	required: { type: Boolean, default: undefined },
	name: { type: String, default: undefined },
	id: { type: String, default: undefined },
	value: { type: String, default: undefined },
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
	<SwitchRoot
		data-slot="switch"
		v-bind="forwarded"
		:class="
			cn(
				'peer inline-flex h-5 w-9 shrink-0 items-center rounded-full border-2 border-transparent shadow-xs outline-none transition-colors duration-150 ease-out focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 focus-visible:ring-offset-background disabled:cursor-not-allowed disabled:opacity-50 data-[state=checked]:bg-primary data-[state=unchecked]:bg-input',
				props.class,
			)
		"
	>
		<SwitchThumb
			data-slot="switch-thumb"
			class="pointer-events-none block size-4 rounded-full bg-background shadow ring-0 transition-transform duration-150 ease-out data-[state=checked]:translate-x-4 data-[state=unchecked]:translate-x-0 rtl:data-[state=checked]:-translate-x-4 motion-reduce:transition-none"
		/>
	</SwitchRoot>
</template>
