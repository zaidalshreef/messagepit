<script setup>
import { Bell, Info } from "lucide-vue-next";
import OTPNotifications from "../OTPNotifications.vue";
import { t } from "../../stores/locale";

defineProps({
	environment: { type: Object, default: null },
});
</script>

<template>
	<div class="settings-otp flex min-h-[var(--density-row)] items-start gap-[var(--density-gap)] px-4 py-2.5">
		<span
			class="grid size-8 shrink-0 place-items-center rounded-md border border-border bg-background text-primary"
			aria-hidden="true"
		>
			<Bell class="size-4" />
		</span>
		<div v-if="environment" class="min-w-0 flex-1 pt-1" data-settings-item="otp">
			<OTPNotifications :environment="environment" placement="settings" />
		</div>
		<div v-else class="grid min-w-0 flex-1 gap-0.5">
			<h3 id="settings-otp-title" class="m-0 text-sm leading-5 font-medium text-foreground">
				{{ t("OTP notifications") }}
			</h3>
			<p class="m-0 text-xs leading-5 text-muted-foreground">
				{{ t("Receive codes from captured email and SMS for the environment selected in the top bar.") }}
			</p>
			<p
				class="mt-2 mb-0 flex items-start gap-2 rounded-md border border-dashed border-border px-3 py-2 text-xs leading-5 text-muted-foreground"
				data-settings-item="otp-missing-environment"
			>
				<Info class="mt-px size-4 shrink-0" aria-hidden="true" />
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
	content: "";
	position: absolute;
	top: 0.15rem;
	inset-inline-end: 0.25rem;
	width: 0.8rem;
	height: 0.8rem;
	background-color: var(--muted-foreground);
	mask: url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='black' stroke-width='2' stroke-linecap='round' stroke-linejoin='round'%3E%3Cpath d='m6 9 6 6 6-6'/%3E%3C/svg%3E")
		center / contain no-repeat;
	-webkit-mask: url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='black' stroke-width='2' stroke-linecap='round' stroke-linejoin='round'%3E%3Cpath d='m6 9 6 6 6-6'/%3E%3C/svg%3E")
		center / contain no-repeat;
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
