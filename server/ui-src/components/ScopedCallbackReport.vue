<script setup>
import { computed, onBeforeUnmount, ref } from "vue";
import axios from "axios";
import { locale, t } from "../stores/locale";

const props = defineProps({
	url: { type: String, required: true },
	kind: { type: String, default: "sms" },
});
const report = ref(null);
const error = ref("");
const loading = ref(false);
let controller = null;

const description = computed(() => {
	const descriptions = {
		not_recorded:
			"No callback activity was recorded. It may not have been requested or enabled, or this message may predate activity reporting.",
		pending: "Waiting to start.",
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
	processed: "Processed",
	incoming: "Incoming email",
	queued: "Queued",
	received: "Received",
	sent: "Sent",
	delivered: "Delivered",
	deferred: "Deferred",
	bounce: "Bounced",
	dropped: "Dropped",
	open: "Opened",
	click: "Clicked",
	spamreport: "Spam report",
	unsubscribe: "Unsubscribed",
	group_unsubscribe: "Group unsubscribed",
	group_resubscribe: "Group resubscribed",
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
const emailCounts = computed(() => [
	{ label: "Pending", value: report.value?.pending },
	{ label: "In progress", value: report.value?.running },
	{ label: "Completed", value: report.value?.completed },
	{ label: "Failed", value: report.value?.failed },
	{ label: "Stopped", value: report.value?.stopped },
]);

function label(values, key, fallback) {
	return Object.prototype.hasOwnProperty.call(values, key) ? values[key] : fallback;
}

function validSMSAttempts(attempts) {
	return (
		Array.isArray(attempts) &&
		attempts.length <= 6 &&
		attempts.every(
			(attempt) =>
				attempt &&
				typeof attempt.status === "string" &&
				typeof attempt.outcome === "string" &&
				Number.isInteger(attempt.attempt) &&
				(attempt.http_status === undefined || Number.isInteger(attempt.http_status)),
		)
	);
}

function historyDate(value) {
	const date = new Date(value);
	return Number.isNaN(date.valueOf())
		? ""
		: date.toLocaleString(locale.value === "ar" ? "ar-SA-u-ca-gregory" : undefined);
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
		const validEmail =
			response.data &&
			Array.isArray(response.data.recent) &&
			response.data.recent.length <= 10 &&
			response.data.recent.every(
				(attempt) =>
					attempt &&
					typeof attempt.event === "string" &&
					typeof attempt.outcome === "string" &&
					Number.isInteger(attempt.attempt) &&
					(attempt.http_status === undefined || Number.isInteger(attempt.http_status)),
			) &&
			["total", "pending", "running", "completed", "failed", "stopped"].every(
				(key) => Number.isSafeInteger(response.data[key]) && response.data[key] >= 0,
			) &&
			response.data.total ===
				response.data.pending +
					response.data.running +
					response.data.completed +
					response.data.failed +
					response.data.stopped;
		if (props.kind === "email" && !validEmail) throw new Error("invalid callback report");
		if (
			props.kind === "sms" &&
			(!response.data ||
				typeof response.data.state !== "string" ||
				!validSMSAttempts(response.data.attempts) ||
				(response.data.previous !== undefined &&
					(!Array.isArray(response.data.previous) ||
						response.data.previous.length > 20 ||
						!response.data.previous.every(
							(previous) =>
								previous &&
								["completed", "failed", "stopped"].includes(previous.state) &&
								validSMSAttempts(previous.attempts),
						))))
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
	<section class="mt-3 border-top pt-3" aria-labelledby="callback-title">
		<div class="d-flex flex-wrap align-items-center justify-content-between gap-2">
			<h4 id="callback-title" class="h6 mb-0">{{ t("Callback activity") }}</h4>
			<button type="button" class="btn btn-sm btn-outline-secondary" :disabled="loading" @click="load">
				{{ t(report ? "Refresh callback activity" : "View callback activity") }}
			</button>
		</div>
		<p class="small text-muted mt-2 mb-0">
			{{
				t(
					kind === "email"
						? "These are simulated callbacks, not email delivery confirmation."
						: "These are callback requests, not SMS delivery confirmation.",
				)
			}}
		</p>
		<p v-if="loading" class="small text-muted mt-2 mb-0" role="status">{{ t("Loading callback activity…") }}</p>
		<p v-if="error" class="small text-danger mt-2 mb-0" role="status">{{ t(error) }}</p>
		<div v-if="report" class="small mt-2" role="status">
			<template v-if="kind === 'email'">
				<p v-if="report.total === 0" class="mb-1">{{ t("No email callback activity was recorded.") }}</p>
				<template v-else>
					<p class="text-muted mb-2">{{ t("Each sequence represents one recipient and destination.") }}</p>
					<dl class="d-flex flex-wrap gap-3 mb-2">
						<div v-for="count in emailCounts" :key="count.label">
							<dt class="fw-normal text-muted">{{ t(count.label) }}</dt>
							<dd class="fw-semibold mb-0">{{ count.value }}</dd>
						</div>
					</dl>
					<template v-if="report.recent.length">
						<p class="text-muted mb-1">{{ t("Recent attempts across the latest updated sequences:") }}</p>
						<ol class="mb-2 ps-3">
							<li v-for="(attempt, index) in report.recent" :key="index">
								{{ t(label(statusNames, attempt.event, "Unknown event")) }} ·
								{{ t("Attempt {number}", { number: attempt.attempt }) }} ·
								{{ t(label(outcomeNames, attempt.outcome, "Unknown outcome"))
								}}<span v-if="attempt.http_status">
									(<bdi dir="ltr">HTTP {{ attempt.http_status }}</bdi
									>)</span
								>
							</li>
						</ol>
					</template>
				</template>
			</template>
			<p v-else class="mb-1">{{ t(description) }}</p>
			<p v-if="updated" class="text-muted mb-2">
				{{ t("Updated:") }} <bdi dir="auto">{{ updated }}</bdi>
			</p>
			<ol v-if="kind === 'sms' && report.attempts?.length" class="mb-0 ps-3">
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
			<details v-if="kind === 'sms' && report.previous?.length" class="mt-3">
				<summary>{{ t("Previous callback sequences") }}</summary>
				<p class="text-muted mt-2 mb-2">
					{{ t("The latest 20 previous sequences are retained with this capture.") }}
				</p>
				<section v-for="(previous, index) in report.previous" :key="index" class="mb-3">
					<p class="mb-1">
						<strong>{{
							t(
								label(
									{ completed: "Completed", failed: "Failed", stopped: "Stopped" },
									previous.state,
									"Unknown callback status.",
								),
							)
						}}</strong>
						<span v-if="historyDate(previous.updated_at)">
							· <bdi>{{ historyDate(previous.updated_at) }}</bdi></span
						>
					</p>
					<ol class="mb-0 ps-3">
						<li v-for="(attempt, attemptIndex) in previous.attempts" :key="attemptIndex">
							{{ t(label(statusNames, attempt.status, "Unknown event")) }} ·
							{{ t("Attempt {number}", { number: attempt.attempt }) }} ·
							{{ t(label(outcomeNames, attempt.outcome, "Unknown outcome")) }}
							<span v-if="attempt.http_status"
								>(<bdi dir="ltr">HTTP {{ attempt.http_status }}</bdi
								>)</span
							>
						</li>
					</ol>
				</section>
			</details>
		</div>
	</section>
</template>
