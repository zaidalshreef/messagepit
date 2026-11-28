<script setup>
import { t } from "../stores/locale";

defineProps({
	settings: { type: Object, default: null },
	unavailable: { type: Boolean, default: false },
});

function requested(value) {
	if (value === true) return "Requested";
	if (value === false) return "Not requested";
	if (value == null) return "Not specified";
	return "Unavailable";
}
</script>

<template>
	<section v-if="settings || unavailable" class="grid gap-2" :aria-label="t('Requested delivery settings')">
		<h4 class="text-sm font-semibold tracking-tight">{{ t("Requested delivery settings") }}</h4>
		<p class="text-xs text-muted-foreground">
			{{
				t(
					"These are application requests only. They do not confirm delivery over TLS, certificate verification, or DKIM signing.",
				)
			}}
		</p>
		<p v-if="unavailable" class="text-xs text-muted-foreground">
			{{ t("The requested delivery settings could not be interpreted for this message.") }}
		</p>
		<dl v-else class="m-0 grid gap-x-4 gap-y-1.5 text-sm sm:grid-cols-[8rem_minmax(0,1fr)]">
			<div class="contents">
				<dt class="text-xs font-medium text-muted-foreground">{{ t("Require TLS") }}:</dt>
				<dd
					class="m-0 min-w-0 break-words"
					:class="{ 'font-semibold': typeof settings?.require_tls === 'boolean' }"
				>
					{{ t(requested(settings?.require_tls)) }}
				</dd>
			</div>
			<div class="contents">
				<dt class="text-xs font-medium text-muted-foreground">{{ t("Skip TLS certificate verification") }}:</dt>
				<dd
					class="m-0 min-w-0 break-words"
					:class="{ 'font-semibold': typeof settings?.skip_tls_verification === 'boolean' }"
				>
					{{ t(requested(settings?.skip_tls_verification)) }}
				</dd>
			</div>
			<div class="contents">
				<dt class="text-xs font-medium text-muted-foreground">{{ t("DKIM signing") }}:</dt>
				<dd class="m-0 min-w-0 break-words" :class="{ 'font-semibold': typeof settings?.dkim === 'boolean' }">
					{{ t(requested(settings?.dkim)) }}
				</dd>
			</div>
		</dl>
	</section>
</template>
