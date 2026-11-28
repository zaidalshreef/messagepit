<script setup>
import { useCommon } from "../composables/useCommon";
import { t } from "../stores/locale";

const { resolve } = useCommon();
const assetRevision = document.getElementById("app")?.dataset.assetRevision || "dev";

defineProps({
	to: { type: [String, Object], default: "/" },
});
defineEmits(["click"]);
</script>

<template>
	<RouterLink
		:to="to"
		class="devlab-brand"
		data-shell-brand="mim-devlab"
		:aria-label="'MIM DevLab'"
		@click="$emit('click')"
	>
		<span class="devlab-logo">
			<img
				:src="resolve('/favicon.svg?' + assetRevision)"
				alt=""
				width="48"
				height="48"
				data-brand-mark="mim-devlab"
			/>
		</span>
		<span class="devlab-product"
			><bdi dir="ltr">MIM DevLab</bdi><span>{{ t("Developer workspace") }}</span></span
		>
	</RouterLink>
</template>
