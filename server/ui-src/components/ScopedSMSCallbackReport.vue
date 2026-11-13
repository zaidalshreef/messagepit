<script setup>
import { computed, onBeforeUnmount, ref } from "vue";
import axios from "axios";
import { locale, t } from "../stores/locale";

const props = defineProps({ url: { type: String, required: true } });
const report = ref(null);
const error = ref("");
const loading = ref(false);
let controller = null;

const description = computed(() => {
	const descriptions = {
		not_recorded:
			"No callback activity was recorded. It may not have been requested or enabled, or this message may predate activity reporting.",
		pending: "Waiting to start. A restart can interrupt delivery.",
		running: "Delivery may be in progress or interrupted. Refresh to check.",
		completed: "Callback sequence completed; the receiver accepted each recorded event.",
		failed: "Callback delivery stopped after an error.",
		stopped: "The callback could not be authorized or checked.",
	};
	return label(descriptions, report.value?.state, "Unknown callback status.");
});
const updated = computed(() => {
	if (!report.value?.updated_at) return "";
	const date = new Date(report.value.updated_at);
	return Number.isNaN(date.valueOf())
		? ""
		: date.toLocaleString(locale.value === "ar" ? "ar-SA-u-ca-gregory" : undefined);
});
const statusNames = {
	queued: "Queued",
	sent: "Sent",
	delivered: "Delivered",
	failed: "Failed",
	undelivered: "Undelivered",
};
const outcomeNames = {
	accepted: "Accepted by receiver",
	http_error: "Receiver returned a non-success response",
	network_error: "Network request failed",
	timeout: "Timed out",
	blocked: "Authorization or policy check did not pass",
};

function label(values, key, fallback) {
	return Object.prototype.hasOwnProperty.call(values, key) ? values[key] : fallback;
}

async function load() {
	controller?.abort();
	const current = new AbortController();
	controller = current;
	loading.value = true;
	error.value = "";
	report.value = null;
	try {
		const response = await axios.get(props.url, { signal: current.signal });
		if (
			!response.data ||
			typeof response.data.state !== "string" ||
			!Array.isArray(response.data.attempts) ||
			response.data.attempts.length > 6 ||
			!response.data.attempts.every(
				(attempt) =>
					attempt &&
					typeof attempt.status === "string" &&
					typeof attempt.outcome === "string" &&
					Number.isInteger(attempt.attempt) &&
					(attempt.http_status === undefined || Number.isInteger(attempt.http_status)),
			)
		) {
			throw new Error("invalid callback report");
		}
		if (!current.signal.aborted) report.value = response.data;
	} catch {
		if (!current.signal.aborted) error.value = "Unable to load callback activity. Try again.";
	} finally {
		if (!current.signal.aborted) loading.value = false;
	}
}

onBeforeUnmount(() => controller?.abort());
</script>

<template>
	<section class="mt-3 border-top pt-3" aria-labelledby="sms-callback-title">
		<div class="d-flex flex-wrap align-items-center justify-content-between gap-2">
			<h4 id="sms-callback-title" class="h6 mb-0">{{ t("Callback activity") }}</h4>
			<button type="button" class="btn btn-sm btn-outline-secondary" :disabled="loading" @click="load">
				{{ t(report ? "Refresh callback activity" : "View callback activity") }}
			</button>
		</div>
		<p class="small text-muted mt-2 mb-0">{{ t("These are callback requests, not SMS delivery confirmation.") }}</p>
		<p v-if="loading" class="small text-muted mt-2 mb-0" role="status">{{ t("Loading callback activity…") }}</p>
		<p v-if="error" class="small text-danger mt-2 mb-0" role="status">{{ t(error) }}</p>
		<div v-if="report" class="small mt-2" role="status">
			<p class="mb-1">{{ t(description) }}</p>
			<p v-if="updated" class="text-muted mb-2">
				{{ t("Updated:") }} <bdi dir="auto">{{ updated }}</bdi>
			</p>
			<ol v-if="report.attempts?.length" class="mb-0 ps-3">
				<li v-for="(attempt, index) in report.attempts" :key="index">
					{{ t(label(statusNames, attempt.status, "Unknown event")) }} ·
					{{ t("Attempt {number}", { number: attempt.attempt }) }} ·
					{{ t(label(outcomeNames, attempt.outcome, "Unknown outcome"))
					}}<span v-if="attempt.http_status">
						(<bdi dir="ltr">HTTP {{ attempt.http_status }}</bdi
						>)</span
					>
				</li>
			</ol>
		</div>
	</section>
</template>
