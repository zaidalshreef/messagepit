<script setup>
import OTPNotifications from "../OTPNotifications.vue";
import { t } from "../../stores/locale";

defineProps({
	environment: { type: Object, default: null },
});
</script>

<template>
	<div class="settings-otp flex items-start gap-3.5 px-5 py-3.5">
		<span
			class="grid size-9 shrink-0 place-items-center rounded-lg border border-border bg-background text-base text-[var(--primary)]"
			aria-hidden="true"
		>
			<i class="bi bi-bell"></i>
		</span>
		<div v-if="environment" class="min-w-0 flex-1 pt-2" data-settings-item="otp">
			<OTPNotifications :environment="environment" placement="settings" />
		</div>
		<div v-else class="grid min-w-0 flex-1 gap-0.5">
			<h3 id="settings-otp-title" class="m-0 text-sm leading-5 font-medium text-foreground">
				{{ t("OTP notifications") }}
			</h3>
			<p class="m-0 text-[0.8125rem] leading-5 text-muted-foreground">
				{{ t("Receive codes from captured email and SMS for the environment selected in the top bar.") }}
			</p>
			<p
				class="mt-2 mb-0 flex items-start gap-2 rounded-md border border-dashed border-border px-3 py-2 text-[0.8125rem] leading-5 text-muted-foreground"
				data-settings-item="otp-missing-environment"
			>
				<i class="bi bi-info-circle mt-px shrink-0" aria-hidden="true"></i>
				<span>{{ t("Select a project environment in the top bar to manage OTP notifications.") }}</span>
			</p>
		</div>
	</div>
</template>

<style scoped>
/* OTPNotifications owns this markup; in Settings its <summary> doubles as the row title with a status. */
.settings-otp :deep(.devlab-otp-notifications > summary) {
	position: relative;
	display: flex;
	flex-wrap: wrap;
	align-items: baseline;
	gap: 0 0.375rem;
	width: 100%;
	padding-inline-end: 1.75rem;
	border-radius: calc(var(--radius) - 4px);
	color: var(--foreground);
	font-size: 0.875rem;
	font-weight: 500;
	line-height: 1.25rem;
	list-style: none;
}
.settings-otp :deep(.devlab-otp-notifications > summary::-webkit-details-marker) {
	display: none;
}
.settings-otp :deep(.devlab-otp-notifications > summary::after) {
	content: "\f282" / "";
	position: absolute;
	top: 0.2rem;
	inset-inline-end: 0.25rem;
	color: var(--muted-foreground);
	font-family: "bootstrap-icons";
	font-size: 0.8rem;
	line-height: 1;
	transition: transform 200ms var(--devlab-ease-out);
}
.settings-otp :deep(.devlab-otp-notifications[open] > summary::after) {
	transform: rotate(180deg);
}
.settings-otp :deep(.devlab-otp-notifications > summary [role="status"]) {
	font-weight: 400;
}
.settings-otp :deep(.devlab-otp-notifications p) {
	max-width: 42rem;
	font-size: 0.8125rem;
	line-height: 1.25rem;
}
</style>
