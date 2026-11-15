<script setup>
import { computed, nextTick, onBeforeUnmount, ref } from "vue";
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
const batchEndpoint = resolve(
	props.environment
		? `/api/v1/environments/${encodeURIComponent(props.environment)}/scheduled-email-batches`
		: "/api/v1/scheduled-email-batches",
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
const batchButtons = ref([]);
const batchCancelButtons = ref([]);
const batchKeepButtons = ref([]);
let listVersion = 0;
let listLoading = false;

const groups = computed(() => {
	const result = [];
	const batches = new Map();
	for (const item of items.value) {
		const batchId = typeof item.batch_id === "string" ? item.batch_id : "";
		if (!batchId) {
			result.push({ key: `email:${item.id}`, batchId: "", items: [item] });
			continue;
		}
		const status = item.batch_status === undefined ? "" : item.batch_status;
		const validStatus = ["", "pause", "cancel"].includes(status) ? status : "unknown";
		let group = batches.get(batchId);
		if (!group) {
			group = { key: `batch:${batchId}`, batchId, status: validStatus, items: [] };
			batches.set(batchId, group);
			result.push(group);
		} else if (group.status !== validStatus) {
			group.status = "unknown";
		}
		group.items.push(item);
	}
	return result;
});
const hasBatches = computed(() => groups.value.some((group) => group.batchId));

function batchStatus(status) {
	return (
		{ "": "Batch waiting", pause: "Batch paused", cancel: "Batch canceled" }[status] || "Batch status unavailable"
	);
}

function entryKey(item) {
	return `email:${item.id}`;
}

function batchKey(group) {
	return `batch:${group.batchId}:${group.status}`;
}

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
		if (!quiet || error.value === "Unable to load scheduled emails. Try again.") error.value = "";
	} catch {
		if (version === listVersion && !controller.signal.aborted)
			error.value = "Unable to load scheduled emails. Try again.";
	} finally {
		listLoading = false;
		if (!controller.signal.aborted) loading.value = false;
	}
}

async function openConfirmation(item) {
	confirming.value = entryKey(item);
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
	busy.value = entryKey(item);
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

async function openBatchConfirmation(group) {
	confirming.value = batchKey(group);
	await nextTick();
	batchKeepButtons.value[0]?.focus();
}

async function keepBatch(group) {
	confirming.value = "";
	await nextTick();
	batchCancelButtons.value.find((button) => button.dataset.batchId === group.batchId)?.focus();
}

async function changeBatch(group, status) {
	if (!props.canWrite || busy.value || group.status === "unknown") return;
	busy.value = `batch:${group.batchId}`;
	listVersion++;
	error.value = "";
	notice.value = "";
	let changed = false;
	try {
		await axios.patch(
			`${batchEndpoint}/${encodeURIComponent(group.batchId)}`,
			{ expected_status: group.status, status },
			{ signal: controller.signal },
		);
		items.value = items.value.map((item) =>
			item.batch_id === group.batchId ? { ...item, batch_status: status } : item,
		);
		confirming.value = "";
		notice.value =
			status === "pause"
				? "Batch paused."
				: status === "cancel"
					? "Batch cancellation scheduled."
					: group.status === "cancel"
						? "Batch cancellation undone."
						: "Batch resumed.";
		changed = true;
	} catch (failure) {
		if (!controller.signal.aborted) {
			const code = failure.response?.status;
			if (code === 404 || code === 409)
				error.value = "This batch changed or can no longer be modified. Refresh the list.";
			else if (code === 429)
				error.value = "Too many batches are paused or canceled. Resume a batch and try again.";
			else error.value = "The batch change could not be confirmed. Refresh the list before retrying.";
		}
	} finally {
		if (!controller.signal.aborted) {
			busy.value = "";
			if (changed) {
				await nextTick();
				const button = batchButtons.value.find((entry) => entry.dataset.batchId === group.batchId);
				(button || refreshButton.value)?.focus();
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
				<div v-if="hasBatches" class="small text-muted mb-3">
					<p class="mb-1">
						{{
							t(
								"Pause or cancel at least 10 minutes before the next scheduled time. Paused work is held until resumed and expires 72 hours after its scheduled time.",
							)
						}}
					</p>
					<p class="mb-0">
						{{
							t(
								"Canceled work remains queued until its scheduled time, then is discarded. You can undo cancellation before then.",
							)
						}}
					</p>
				</div>
				<ul class="devlab-scheduled-list list-unstyled mb-0">
					<li v-for="group in groups" :key="group.key">
						<component :is="group.batchId ? 'details' : 'div'" :open="group.batchId ? true : undefined">
							<summary v-if="group.batchId" class="py-3 border-bottom">
								<strong>{{ t("Scheduled batch") }}</strong>
								<code class="text-break mx-1" dir="ltr">{{ group.batchId }}</code>
								<span class="small text-muted">
									· {{ t(batchStatus(group.status)) }} ·
									{{ t("Scheduled entries: {count}", { count: group.items.length }) }}
								</span>
							</summary>
							<div
								v-if="group.batchId && canWrite && group.status !== 'unknown'"
								class="devlab-scheduled-actions py-2"
							>
								<template v-if="confirming === batchKey(group)">
									<span class="small">{{ t("Cancel this entire batch?") }}</span>
									<button
										ref="batchKeepButtons"
										type="button"
										class="btn btn-outline-secondary btn-sm"
										:disabled="!!busy"
										@click="keepBatch(group)"
									>
										{{ t("Keep") }}
									</button>
									<button
										type="button"
										class="btn btn-danger btn-sm"
										:disabled="!!busy"
										@click="changeBatch(group, 'cancel')"
									>
										{{ t("Cancel batch") }}
									</button>
								</template>
								<template v-else>
									<button
										v-if="group.status === ''"
										ref="batchButtons"
										type="button"
										:data-batch-id="group.batchId"
										class="btn btn-outline-primary btn-sm"
										:disabled="!!busy"
										:aria-label="t('Pause batch: {id}', { id: group.batchId })"
										@click="changeBatch(group, 'pause')"
									>
										{{ t("Pause") }}
									</button>
									<button
										v-if="group.status === 'pause' || group.status === 'cancel'"
										ref="batchButtons"
										type="button"
										:data-batch-id="group.batchId"
										class="btn btn-outline-primary btn-sm"
										:disabled="!!busy"
										:aria-label="
											group.status === 'cancel'
												? t('Undo cancellation for batch: {id}', { id: group.batchId })
												: t('Resume batch: {id}', { id: group.batchId })
										"
										@click="changeBatch(group, '')"
									>
										{{ t(group.status === "cancel" ? "Undo cancellation" : "Resume") }}
									</button>
									<button
										v-if="group.status !== 'cancel'"
										ref="batchCancelButtons"
										type="button"
										:data-batch-id="group.batchId"
										class="btn btn-outline-danger btn-sm"
										:disabled="!!busy"
										:aria-label="t('Cancel batch: {id}', { id: group.batchId })"
										@click="openBatchConfirmation(group)"
									>
										{{ t("Cancel batch") }}
									</button>
								</template>
							</div>
							<ul class="list-unstyled mb-0" :role="group.batchId ? undefined : 'presentation'">
								<li v-for="item in group.items" :key="item.id" class="devlab-scheduled-row">
									<div class="devlab-scheduled-info">
										<strong dir="auto">{{ item.subject || t("Untitled email") }}</strong>
										<span class="small text-muted"
											><time :datetime="item.due_at">{{ dueTime(item.due_at) }}</time> ·
											{{ t("Messages: {count}", { count: item.count }) }}</span
										>
										<span
											class="small"
											:class="
												item.attempts && (!group.batchId || !group.status)
													? 'devlab-scheduled-retry'
													: 'text-muted'
											"
											>{{
												group.batchId && group.status
													? t(batchStatus(group.status))
													: item.attempts
														? t("Capture failed. Retrying.")
														: t("Waiting for scheduled time")
											}}</span
										>
										<code v-if="item.message_id" class="small text-muted" dir="ltr">{{
											item.message_id
										}}</code>
									</div>
									<div v-if="canWrite" class="devlab-scheduled-actions">
										<template v-if="confirming === entryKey(item)">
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
						</component>
					</li>
				</ul>
			</template>
		</div>
	</section>
</template>
