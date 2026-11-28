<script setup>
import { computed } from "vue";
import { canDisplayWebhookText } from "../composables/webhookText";
import { locale, t } from "../stores/locale";
import ScopedWebhookHeaderCheck from "./ScopedWebhookHeaderCheck.vue";
import ScopedWebhookHMACCheck from "./ScopedWebhookHMACCheck.vue";
import ScopedWebhookJSONCheck from "./ScopedWebhookJSONCheck.vue";
import ScopedWebhookSchemaCheck from "./ScopedWebhookSchemaCheck.vue";

const props = defineProps({
	message: { type: Object, required: true },
	bodyUrl: { type: String, required: true },
	assertionUrl: { type: String, required: true },
	schemaAssertionUrl: { type: String, required: true },
	headerAssertionUrl: { type: String, required: true },
	hmacAssertionUrl: { type: String, required: true },
});
const headers = computed(() => Object.entries(props.message.Headers || {}).sort(([a], [b]) => a.localeCompare(b)));
const bodyDisplayable = computed(() => canDisplayWebhookText(props.message.Body, props.message.BodyIsUTF8));
const bodySize = computed(() =>
	new Intl.NumberFormat(locale.value === "ar" ? "ar-SA" : "en").format(props.message.BodySize),
);
</script>

<template>
	<div class="devlab-webhook-detail">
		<h3 class="devlab-webhook-heading text-sm font-semibold tracking-tight">
			<span class="devlab-webhook-method" dir="ltr">{{ message.Method }}</span>
			<bdi dir="ltr">{{ message.Path }}</bdi>
		</h3>
		<dl class="devlab-webhook-metadata">
			<div v-if="message.Authority">
				<dt>{{ t("Request authority") }}</dt>
				<dd>
					<bdi dir="ltr">{{ message.Authority }}</bdi>
				</dd>
			</div>
			<div v-if="message.EscapedPath && message.EscapedPath !== message.Path">
				<dt>{{ t("Escaped path") }}</dt>
				<dd>
					<bdi dir="ltr">{{ message.EscapedPath }}</bdi>
				</dd>
			</div>
			<div v-if="message.Query">
				<dt>{{ t("Query string") }}</dt>
				<dd>
					<bdi dir="ltr">{{ message.Query }}</bdi>
				</dd>
			</div>
			<div>
				<dt>{{ t("Content type") }}</dt>
				<dd>
					<bdi v-if="message.ContentType" dir="ltr">{{ message.ContentType }}</bdi
					><span v-else>{{ t("Not provided") }}</span>
				</dd>
			</div>
			<div>
				<dt>{{ t("Body size") }}</dt>
				<dd>{{ t(message.BodySize === 1 ? "{count} byte" : "{count} bytes", { count: bodySize }) }}</dd>
			</div>
		</dl>
		<section class="devlab-webhook-section">
			<div class="mb-2 flex flex-wrap items-baseline justify-between gap-2">
				<h4 class="m-0">{{ t("Request body") }}</h4>
				<a :href="bodyUrl" class="text-xs text-primary underline-offset-4 hover:underline">{{
					t("Download body")
				}}</a>
			</div>
			<p v-if="!bodyDisplayable" class="text-xs text-muted-foreground">
				{{ t("This body contains bytes that cannot be displayed as text.") }}
			</p>
			<pre
				v-else-if="message.Body"
				class="devlab-webhook-body rounded-lg border border-border bg-muted/40 font-mono text-xs leading-relaxed"
				role="region"
				:aria-label="t('Request body')"
				tabindex="0"
				dir="auto"
				>{{ message.Body }}</pre
			>
			<p v-else class="text-xs text-muted-foreground">{{ t("No request body.") }}</p>
		</section>
		<ScopedWebhookJSONCheck :url="assertionUrl" />
		<ScopedWebhookSchemaCheck :url="schemaAssertionUrl" />
		<ScopedWebhookHMACCheck :url="hmacAssertionUrl" />
		<section class="devlab-webhook-section">
			<h4>
				{{ t("Request headers") }}
				<span class="text-muted-foreground" aria-hidden="true">({{ headers.length }})</span>
			</h4>
			<dl v-if="headers.length" class="devlab-webhook-headers">
				<div v-for="[name, values] in headers" :key="name">
					<dt>
						<bdi dir="ltr">{{ name }}</bdi>
					</dt>
					<dd>
						<div v-for="(value, index) in values" :key="index">
							<bdi dir="auto">{{ value }}</bdi>
						</div>
					</dd>
				</div>
			</dl>
			<p v-else class="text-xs text-muted-foreground">{{ t("No request headers.") }}</p>
			<ScopedWebhookHeaderCheck :url="headerAssertionUrl" />
		</section>
	</div>
</template>
