<script setup>
import { computed } from "vue";
import { t } from "../stores/locale";
import EmailTrackingSettings from "./EmailTrackingSettings.vue";
import EmailDeliverySecurity from "./EmailDeliverySecurity.vue";
import EmailUnsubscribe from "./EmailUnsubscribe.vue";

const props = defineProps({
	message: { type: Object, required: true },
	/** Reading pane: From/To only — bury tracking/security in Inspect. */
	compact: { type: Boolean, default: false },
});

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
	<p v-if="localCopyRecipients.length" class="text-sm text-muted-foreground">
		{{ t("The original recipient information remains unchanged in this copy.") }}
	</p>
	<section
		class="devlab-email-recipients"
		data-inbox-recipients
		role="region"
		:aria-labelledby="'inbox-recipients-' + message.ID"
	>
		<h4 :id="'inbox-recipients-' + message.ID" class="sr-only">{{ t("Recipients") }}</h4>
		<dl class="devlab-email-metadata mb-0">
			<div v-if="message.EmailStream">
				<dt>{{ t("Email stream") }}</dt>
				<dd>
					<bdi class="break-words" dir="ltr" translate="no">{{ message.EmailStream }}</bdi>
				</dd>
			</div>
			<div v-for="row in rows" :key="row.label" :data-recipient-field="row.label">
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
					<span v-else class="text-muted-foreground">{{ t("No address available") }}</span>
				</dd>
			</div>
			<div v-if="localCopyRecipients.length">
				<dt>{{ t("New local envelope recipients") }}</dt>
				<dd>
					<ul class="list-unstyled mb-0">
						<li v-for="(recipient, index) in localCopyRecipients" :key="index">
							<bdi class="break-words" dir="ltr" translate="no">{{ recipient }}</bdi>
						</li>
					</ul>
				</dd>
			</div>
		</dl>
	</section>
	<template v-if="!compact">
		<EmailUnsubscribe :message="message" />
		<EmailTrackingSettings :tracking="message.Tracking" :unavailable="message.TrackingUnavailable" />
		<EmailDeliverySecurity
			:settings="message.DeliverySecurity"
			:unavailable="message.DeliverySecurityUnavailable"
		/>
	</template>
</template>
