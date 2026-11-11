<script setup>
import { useCommon } from "../composables/useCommon";

const { resolve } = useCommon();

defineProps({
	to: { type: String, default: "/" },
});
defineEmits(["click"]);
</script>

<template>
	<RouterLink :to="to" class="devlab-brand" @click="$emit('click')">
		<span class="devlab-logo">
			<img :src="resolve('/mim-logo.png')" alt="Ministry of Industry and Mineral Resources" />
		</span>
		<span class="devlab-brand-divider" aria-hidden="true"></span>
		<span class="devlab-product">MIM DevLab<span>Developer workspace</span></span>
	</RouterLink>
</template>
