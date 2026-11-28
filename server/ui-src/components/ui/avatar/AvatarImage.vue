<script setup>
import { computed } from "vue";
import { AvatarImage, useForwardPropsEmits } from "reka-ui";
import { cn } from "@/lib/utils";

const props = defineProps({
	src: { type: String, default: undefined },
	referrerPolicy: { type: String, default: undefined },
	crossOrigin: { type: String, default: undefined },
	asChild: { type: Boolean, default: undefined },
	as: { type: [String, Object], default: undefined },
	class: { type: [String, Object, Array], default: "" },
});
const emits = defineEmits(["loadingStatusChange"]);

const delegatedProps = computed(() => {
	const delegated = { ...props };
	delete delegated.class;
	return delegated;
});

const forwarded = useForwardPropsEmits(delegatedProps, emits);
</script>

<template>
	<AvatarImage
		data-slot="avatar-image"
		v-bind="forwarded"
		:class="cn('aspect-square size-full object-cover', props.class)"
	>
	</AvatarImage>
</template>
