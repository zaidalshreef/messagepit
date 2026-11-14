<script setup>
import { nextTick, onBeforeUnmount, ref } from "vue";
import axios from "axios";
import { useCommon } from "../composables/useCommon";
import { locale, t } from "../stores/locale";

const props = defineProps({
	environment: { type: String, default: "" },
	canWrite: { type: Boolean, default: false },
});
const { resolve } = useCommon();
const endpoint = resolve(
	props.environment
		? `/api/v1/environments/${encodeURIComponent(props.environment)}/scheduled-emails`
		: "/api/v1/scheduled-emails",
);
const controller = new AbortController();
const items = ref([]);
const loading = ref(true);
const busy = ref("");
const confirming = ref("");
const error = ref("");
const notice = ref("");
const refreshButton = ref(null);
const cancelButtons = ref([]);
const keepButtons = ref([]);
let listVersion = 0;
let listLoading = false;

function dueTime(value) {
	const date = new Date(value);
	if (Number.isNaN(date.getTime())) return t("Time unavailable");
	return new Intl.DateTimeFormat(locale.value === "ar" ? "ar-SA" : "en-US", {
		calendar: "gregory",
		year: "numeric",
		month: "short",
		day: "numeric",
		hour: "numeric",
		minute: "2-digit",
		timeZoneName: "short",
	}).format(date);
}

async function load(quiet = false) {
	if (busy.value || listLoading || controller.signal.aborted) return;
	listLoading = true;
	const version = ++listVersion;
	if (!quiet) loading.value = true;
	try {
		const response = await axios.get(endpoint, { signal: controller.signal });
		if (version !== listVersion || controller.signal.aborted) return;
		if (!Array.isArray(response.data.scheduled)) throw new Error("Invalid schedule list");
		items.value = response.data.scheduled;
		error.value = "";
	} catch {
		if (version === listVersion && !controller.signal.aborted)
			error.value = "Unable to load scheduled emails. Try again.";
	} finally {
		listLoading = false;
		if (!controller.signal.aborted) loading.value = false;
	}
}

async function openConfirmation(item) {
	confirming.value = item.id;
	await nextTick();
	keepButtons.value[0]?.focus();
}

async function keep(item) {
	confirming.value = "";
	await nextTick();
	cancelButtons.value.find((button) => button.dataset.scheduledId === item.id)?.focus();
}

async function cancel(item) {
	if (!props.canWrite || busy.value) return;
	busy.value = item.id;
	listVersion++;
	error.value = "";
	notice.value = "";
	let canceled = false;
	try {
		await axios.delete(`${endpoint}/${encodeURIComponent(item.id)}`, { signal: controller.signal });
		items.value = items.value.filter((entry) => entry.id !== item.id);
		confirming.value = "";
		notice.value = "Scheduled email canceled.";
		canceled = true;
	} catch (failure) {
		if (!controller.signal.aborted)
			error.value =
				failure.response?.status === 404
					? "This email is no longer pending. Refresh the list."
					: "Cancellation could not be confirmed. Refresh the list before retrying.";
	} finally {
		if (!controller.signal.aborted) {
			busy.value = "";
			if (canceled) {
				await nextTick();
				refreshButton.value?.focus();
			}
		}
	}
}

const timer = window.setInterval(() => load(true), 5000);
onBeforeUnmount(() => {
	window.clearInterval(timer);
	controller.abort();
});
load();
</script>

<template>
	<section
		class="card devlab-inbox mt-3"
		aria-labelledby="scheduled-email-title"
		:aria-busy="loading || !!busy"
		:dir="locale === 'ar' ? 'rtl' : 'ltr'"
		:lang="locale"
	>
		<div class="card-body">
			<div class="devlab-inbox-toolbar">
				<div>
					<h2 id="scheduled-email-title" class="h5 mb-1">{{ t("Scheduled emails") }}</h2>
					<p class="small text-muted mb-0">
						{{
							t(
								"These test messages will appear in the inbox at their scheduled time. No email is delivered.",
							)
						}}
					</p>
				</div>
				<button
					ref="refreshButton"
					type="button"
					class="btn btn-outline-primary btn-sm"
					:disabled="loading || !!busy"
					@click="load()"
				>
					<i class="bi bi-arrow-clockwise me-1" aria-hidden="true"></i>{{ t("Refresh") }}
				</button>
			</div>
			<p v-if="error" class="alert alert-danger mt-3 mb-0" role="alert">{{ t(error) }}</p>
			<p v-if="notice" class="alert alert-success mt-3 mb-0" role="status">{{ t(notice) }}</p>
			<p v-if="loading" class="text-muted mt-3 mb-0" role="status">{{ t("Loading scheduled emails…") }}</p>
			<div v-else-if="!items.length && !error" class="devlab-scheduled-empty">
				<h3 class="h6">{{ t("No scheduled emails") }}</h3>
				<p class="small text-muted mb-0">
					{{
						t(
							"Messages sent with a future capture time will appear here until they are captured or canceled.",
						)
					}}
				</p>
			</div>
			<template v-else-if="items.length">
				<p class="small text-muted mt-3 mb-2">{{ t("Times use your device’s time zone.") }}</p>
				<ul class="devlab-scheduled-list list-unstyled mb-0">
					<li v-for="item in items" :key="item.id" class="devlab-scheduled-row">
						<div class="devlab-scheduled-info">
							<strong dir="auto">{{ item.subject || t("Untitled email") }}</strong>
							<span class="small text-muted"
								><time :datetime="item.due_at">{{ dueTime(item.due_at) }}</time> ·
								{{ t("Messages: {count}", { count: item.count }) }}</span
							>
							<span class="small" :class="item.attempts ? 'devlab-scheduled-retry' : 'text-muted'">{{
								item.attempts ? t("Capture failed. Retrying.") : t("Waiting for scheduled time")
							}}</span>
							<code v-if="item.message_id" class="small text-muted" dir="ltr">{{ item.message_id }}</code>
						</div>
						<div v-if="canWrite" class="devlab-scheduled-actions">
							<template v-if="confirming === item.id">
								<span class="small">{{ t("Cancel this scheduled email?") }}</span>
								<button
									ref="keepButtons"
									type="button"
									class="btn btn-outline-secondary btn-sm"
									:disabled="!!busy"
									@click="keep(item)"
								>
									{{ t("Keep") }}
								</button>
								<button
									type="button"
									class="btn btn-danger btn-sm"
									:disabled="!!busy"
									@click="cancel(item)"
								>
									{{ t("Cancel email") }}
								</button>
							</template>
							<button
								v-else
								ref="cancelButtons"
								type="button"
								:data-scheduled-id="item.id"
								class="btn btn-outline-danger btn-sm"
								:disabled="!!busy"
								:aria-label="
									t('Cancel scheduled email: {subject}', {
										subject: item.subject || t('Untitled email'),
									})
								"
								@click="openConfirmation(item)"
							>
								{{ t("Cancel") }}
							</button>
						</div>
					</li>
				</ul>
			</template>
		</div>
	</section>
</template>
