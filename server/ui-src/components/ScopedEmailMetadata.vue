<script setup>
import { computed } from "vue";
import { t } from "../stores/locale";
import EmailTrackingSettings from "./EmailTrackingSettings.vue";
import EmailDeliverySecurity from "./EmailDeliverySecurity.vue";
import EmailUnsubscribe from "./EmailUnsubscribe.vue";

const props = defineProps({ message: { type: Object, required: true } });

const rows = computed(() =>
	[
		{ label: "From", addresses: props.message.From ? [props.message.From] : [], required: true },
		{ label: "To", addresses: props.message.To || [], required: true },
		{ label: "Cc", addresses: props.message.Cc || [] },
		{ label: "Bcc", addresses: props.message.Bcc || [] },
		{ label: "Reply-To", addresses: props.message.ReplyTo || [] },
	].filter((row) => row.required || row.addresses.length),
);
</script>

<template>
	<dl class="devlab-email-metadata">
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
	</dl>
	<EmailUnsubscribe :message="message" />
	<EmailTrackingSettings :tracking="message.Tracking" :unavailable="message.TrackingUnavailable" />
	<EmailDeliverySecurity :settings="message.DeliverySecurity" :unavailable="message.DeliverySecurityUnavailable" />
</template>
