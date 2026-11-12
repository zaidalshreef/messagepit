<script setup>
import { computed } from "vue";
import { locale, t } from "../stores/locale";

const props = defineProps({ message: { type: Object, required: true } });
const headers = computed(() => Object.entries(props.message.Headers || {}).sort(([a], [b]) => a.localeCompare(b)));
const bodySize = computed(() =>
	new Intl.NumberFormat(locale.value === "ar" ? "ar-SA" : "en").format(props.message.BodySize),
);
</script>

<template>
	<div class="devlab-webhook-detail">
		<h3 class="devlab-webhook-heading h6">
			<span class="devlab-webhook-method" dir="ltr">{{ message.Method }}</span>
			<bdi dir="ltr">{{ message.Path }}</bdi>
		</h3>
		<dl class="devlab-webhook-metadata">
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
			<h4>{{ t("Request body") }}</h4>
			<pre
				v-if="message.Body"
				class="devlab-webhook-body"
				role="region"
				:aria-label="t('Request body')"
				tabindex="0"
				dir="auto"
				>{{ message.Body }}</pre
			>
			<p v-else class="small text-muted mb-0">{{ t("No request body.") }}</p>
		</section>
		<section class="devlab-webhook-section">
			<h4>
				{{ t("Request headers") }} <span class="text-muted" aria-hidden="true">({{ headers.length }})</span>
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
			<p v-else class="small text-muted mb-0">{{ t("No request headers.") }}</p>
		</section>
	</div>
</template>
