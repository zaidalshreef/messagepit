<script setup>
import { computed, onBeforeUnmount, ref, watch } from "vue";
import { t } from "../stores/locale";
import EmailTrackingSettings from "./EmailTrackingSettings.vue";
import EmailDeliverySecurity from "./EmailDeliverySecurity.vue";
import EmailUnsubscribe from "./EmailUnsubscribe.vue";

const props = defineProps({ message: { type: Object, required: true } });

const captureFields = computed(() =>
	[
		{ label: "Capture ID", copyLabel: "Copy capture ID", value: props.message.ID },
		{ label: "Source domain", copyLabel: "Copy source domain", value: props.message.SourceDomain },
	].filter((field) => typeof field.value === "string" && field.value !== ""),
);
const canCopy = typeof navigator.clipboard?.writeText === "function";
const copyFeedback = ref(null);
const copyFeedbackText = computed(() => {
	if (!copyFeedback.value) return "";
	return copyFeedback.value.failed
		? t("Could not copy. Select the value and copy it manually.")
		: t("{field} copied.", { field: t(copyFeedback.value.label) });
});
let copyVersion = 0;

watch(
	() => [props.message.ID, props.message.SourceDomain],
	() => {
		copyVersion++;
		copyFeedback.value = null;
	},
);
onBeforeUnmount(() => copyVersion++);

async function copy(value, label) {
	const version = ++copyVersion;
	copyFeedback.value = null;
	try {
		await navigator.clipboard.writeText(value);
		if (version === copyVersion) copyFeedback.value = { label, failed: false };
	} catch {
		if (version === copyVersion) copyFeedback.value = { failed: true };
	}
}

const rows = computed(() =>
	[
		{ label: "From", addresses: props.message.From ? [props.message.From] : [], required: true },
		{ label: "To", addresses: props.message.To || [], required: true },
		{ label: "Cc", addresses: props.message.Cc || [] },
		{ label: "Bcc", addresses: props.message.Bcc || [] },
		{ label: "Reply-To", addresses: props.message.ReplyTo || [] },
	].filter((row) => row.required || row.addresses.length),
);
const localCopyRecipients = computed(() =>
	Array.isArray(props.message.LocalCopyRecipients) ? props.message.LocalCopyRecipients : [],
);
</script>

<template>
	<p v-if="localCopyRecipients.length" class="small text-muted">
		{{ t("The original recipient information remains unchanged in this copy.") }}
	</p>
	<dl class="devlab-email-metadata">
		<div v-if="message.EmailStream">
			<dt>{{ t("Email stream") }}</dt>
			<dd>
				<bdi class="text-break" dir="ltr" translate="no">{{ message.EmailStream }}</bdi>
			</dd>
		</div>
		<div v-for="field in captureFields" :key="field.label">
			<dt>{{ t(field.label) }}</dt>
			<dd class="d-flex flex-wrap align-items-center gap-2">
				<bdi class="text-break" dir="ltr" translate="no">{{ field.value }}</bdi>
				<button
					v-if="canCopy"
					type="button"
					class="btn btn-sm btn-outline-secondary"
					:aria-label="t(field.copyLabel)"
					@click="copy(field.value, field.label)"
				>
					{{ t("Copy") }}
				</button>
			</dd>
		</div>
		<div v-for="row in rows" :key="row.label">
			<dt>{{ t(row.label) }}</dt>
			<dd>
				<template v-if="row.addresses.length">
					<template v-for="(address, index) in row.addresses" :key="index">
						<span v-if="index">, </span>
						<bdi v-if="address.Name" dir="auto">{{ address.Name }}</bdi>
						<template v-if="address.Address">
							{{ address.Name ? " " : "" }}<bdi dir="ltr">&lt;{{ address.Address }}&gt;</bdi>
						</template>
						<span v-if="!address.Name && !address.Address">{{ t("No address available") }}</span>
					</template>
				</template>
				<span v-else class="text-muted">{{ t("No address available") }}</span>
			</dd>
		</div>
		<div v-if="localCopyRecipients.length">
			<dt>{{ t("New local envelope recipients") }}</dt>
			<dd>
				<ul class="list-unstyled mb-0">
					<li v-for="(recipient, index) in localCopyRecipients" :key="index">
						<bdi class="text-break" dir="ltr" translate="no">{{ recipient }}</bdi>
					</li>
				</ul>
			</dd>
		</div>
	</dl>
	<p v-if="copyFeedbackText" class="small text-muted" role="status">{{ copyFeedbackText }}</p>
	<EmailUnsubscribe :message="message" />
	<EmailTrackingSettings :tracking="message.Tracking" :unavailable="message.TrackingUnavailable" />
	<EmailDeliverySecurity :settings="message.DeliverySecurity" :unavailable="message.DeliverySecurityUnavailable" />
</template>
