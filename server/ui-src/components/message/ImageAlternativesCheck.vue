<script setup>
import { onBeforeUnmount, onMounted, ref } from "vue";
import axios from "axios";
import { Button } from "@/components/ui/button";
import { useCommon } from "../../composables/useCommon";
import { t } from "../../stores/locale";
import EmailImageAlternatives from "../EmailImageAlternatives.vue";

const props = defineProps({ messageId: { type: String, required: true } });
const { resolve } = useCommon();
const result = ref(null);
const loading = ref(false);
const error = ref("");
let controller = null;

async function run() {
	controller?.abort();
	const request = new AbortController();
	controller = request;
	loading.value = true;
	error.value = "";
	result.value = null;
	try {
		const response = await axios.get(
			resolve(`/api/v1/message/${encodeURIComponent(props.messageId)}/image-alternatives`),
			{
				signal: request.signal,
			},
		);
		if (!request.signal.aborted) result.value = response.data;
	} catch (failure) {
		if (!request.signal.aborted)
			error.value =
				failure?.response?.status === 503
					? "Image check is busy. Try again shortly."
					: "Unable to inspect this email.";
	} finally {
		if (controller === request) {
			controller = null;
			loading.value = false;
		}
	}
}

onMounted(run);
onBeforeUnmount(() => controller?.abort());
</script>

<template>
	<p v-if="loading" class="text-xs text-muted-foreground" role="status">{{ t("Checking image alternatives…") }}</p>
	<EmailImageAlternatives v-if="result" :result="result" />
	<div v-if="error" class="space-y-2">
		<p class="text-xs text-destructive" role="status">{{ t(error) }}</p>
		<Button type="button" variant="outline" size="sm" @click="run">{{ t("Try again") }}</Button>
	</div>
</template>
