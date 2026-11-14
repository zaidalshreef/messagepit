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
	<section v-if="settings || unavailable" class="mt-3 mb-3" :aria-label="t('Requested delivery settings')">
		<h4 class="h6">{{ t("Requested delivery settings") }}</h4>
		<p class="small text-muted mb-2">
			{{
				t(
					"These are application requests only. They do not confirm delivery over TLS, certificate verification, or DKIM signing.",
				)
			}}
		</p>
		<p v-if="unavailable" class="small text-muted mb-0">
			{{ t("The requested delivery settings could not be interpreted for this message.") }}
		</p>
		<dl v-else class="small mb-0">
			<div>
				<dt class="d-inline">{{ t("Require TLS") }}:</dt>
				<dd class="d-inline ms-1" :class="{ 'fw-semibold': typeof settings?.require_tls === 'boolean' }">
					{{ t(requested(settings?.require_tls)) }}
				</dd>
			</div>
			<div>
				<dt class="d-inline">{{ t("Skip TLS certificate verification") }}:</dt>
				<dd
					class="d-inline ms-1"
					:class="{ 'fw-semibold': typeof settings?.skip_tls_verification === 'boolean' }"
				>
					{{ t(requested(settings?.skip_tls_verification)) }}
				</dd>
			</div>
			<div>
				<dt class="d-inline">{{ t("DKIM signing") }}:</dt>
				<dd class="d-inline ms-1" :class="{ 'fw-semibold': typeof settings?.dkim === 'boolean' }">
					{{ t(requested(settings?.dkim)) }}
				</dd>
			</div>
		</dl>
	</section>
</template>
