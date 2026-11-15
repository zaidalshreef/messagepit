<script setup>
import { computed, nextTick, onBeforeUnmount, ref, watch } from "vue";
import axios from "axios";
import { createCoalescedRefresh } from "../composables/coalescedRefresh";
import { useCommon } from "../composables/useCommon";
import { canDisplayWebhookText } from "../composables/webhookText";
import OTPNotifications from "./OTPNotifications.vue";
import ScopedEmailBody from "./ScopedEmailBody.vue";
import ScopedEmailInspection from "./ScopedEmailInspection.vue";
import ScopedEmailMetadata from "./ScopedEmailMetadata.vue";
import ScopedEmailTags from "./ScopedEmailTags.vue";
import EmailCaptureMetadata from "./EmailCaptureMetadata.vue";
import ScopedCallbackReport from "./ScopedCallbackReport.vue";
import SMSMediaLinks from "./SMSMediaLinks.vue";
import SimulatedInboundSMS from "./SimulatedInboundSMS.vue";
import SimulatedIncomingEmail from "./SimulatedIncomingEmail.vue";
import LocalEmailCopy from "./LocalEmailCopy.vue";
import SimulatedEmailEvents from "./SimulatedEmailEvents.vue";
import SMSFeedback from "./SMSFeedback.vue";
import SMSScheduleStatus from "./SMSScheduleStatus.vue";
import SMSQueueStatus from "./SMSQueueStatus.vue";
import SimulatedSMSStatus from "./SimulatedSMSStatus.vue";
import ScopedWebhookDetail from "./ScopedWebhookDetail.vue";
import ScopedWebhookReplay from "./ScopedWebhookReplay.vue";
import { locale, t } from "../stores/locale";

const props = defineProps({
	environment: { type: Object, required: true },
	canDelete: { type: Boolean, default: false },
	canManageAi: { type: Boolean, default: false },
	integrationRoute: { type: Object, required: true },
});
const { resolve, getFileSize } = useCommon();
const kind = ref("messages");
const detailKind = ref("messages");
const query = ref("");
const submittedQuery = ref("");
const tagFilter = ref("");
const start = ref(0);
const pageCursors = ref([""]);
const pageIndex = ref(0);
const nextCursor = ref("");
const items = ref([]);
const detail = ref(null);
const emailFiles = computed(() =>
	[
		{ label: "Attachments", parts: detail.value?.Attachments || [] },
		{ label: "Embedded files", parts: detail.value?.Inline || [] },
	].filter((group) => group.parts.length),
);
const emailParts = computed(() => emailFiles.value.flatMap((group) => group.parts));
const detailRegion = ref(null);
const listRegion = ref(null);
const errorRegion = ref(null);
const detailOpen = ref(false);
const code = ref("");
const codeError = ref("");
const bodyNotice = ref("");
const bodyNoticeRegion = ref(null);
const aiEnabled = ref(false);
const aiState = ref("loading");
const aiProviders = ref([]);
const selectedProvider = ref("");
const selectedModel = ref("");
const aiProvider = computed(() => aiProviders.value.find((provider) => provider.id === selectedProvider.value));
const aiResult = ref("");
const aiResultType = ref("");
const aiInputTruncated = ref(false);
const aiError = ref("");
const aiPending = ref(false);
const aiNotice = ref("");
const aiActions = ref(null);
const inspection = ref(null);
const inspectionType = ref("");
const inspectionError = ref("");
const inspectionLoading = ref(false);
const emailView = ref("");
const simulation = ref(null);
const simulationError = ref("");
const callbackVersion = ref(0);
const total = ref(null);
const searchPages = ref({});
const expandedSearch = ref(false);
const busy = ref(false);
const error = ref("");
const localCopyNotice = ref("");
const interruptedCopyEnvironments = ref(new Set());
const copyInterruptedHere = computed(() => interruptedCopyEnvironments.value.has(props.environment.id));
const rawRecovery = ref("");
const live = ref(false);
const newActivity = ref(false);
const smsMediaRefreshFailed = ref(false);
let requestVersion = 0;
let socket = null;
let reconnectTimer = null;
let liveGeneration = 0;
let pendingRefresh = false;
let aiRequestVersion = 0;
let aiController = null;
let inspectionController = null;
let openingSMSDetail = false;
let pendingSMSMediaRefresh = false;

const smsMediaRefresh = createCoalescedRefresh(async (signal) => {
	const version = requestVersion;
	const environmentID = props.environment.id;
	const id = detailKind.value === "sms" ? detail.value?.ID : "";
	if (!id) return;
	try {
		const response = await axios.get(path(`/${encodeURIComponent(id)}`, "sms"), { signal, timeout: 10000 });
		if (
			signal.aborted ||
			version !== requestVersion ||
			environmentID !== props.environment.id ||
			detailKind.value !== "sms" ||
			detail.value?.ID !== id
		)
			return;
		if (response.data.ID !== id || (response.data.MediaURLs && !Array.isArray(response.data.MediaURLs))) {
			throw new Error("Invalid SMS detail");
		}
		const urls = response.data.MediaURLs || [];
		const types = response.data.DeclaredMediaContentTypes || [];
		if (!Array.isArray(types)) throw new Error("Invalid SMS media types");
		detail.value = { ...detail.value, MediaURLs: urls, DeclaredMediaContentTypes: types };
		const item = items.value.find((entry) => entry.ID === id && (entry._kind || kind.value) === "sms");
		if (item) item.MediaCount = urls.length;
		smsMediaRefreshFailed.value = false;
	} catch {
		if (!signal.aborted && version === requestVersion && environmentID === props.environment.id) {
			smsMediaRefreshFailed.value = true;
			newActivity.value = true;
		}
	}
});

function emailRecipients(item) {
	if (!Array.isArray(item.To)) return "";
	return item.To.map((address) => address?.Address || address?.Name || "")
		.filter(Boolean)
		.join(", ");
}

function path(suffix = "", category = kind.value) {
	return resolve(`/api/v1/environments/${encodeURIComponent(props.environment.id)}/${category}${suffix}`);
}

function resetPagination() {
	start.value = 0;
	pageCursors.value = [""];
	pageIndex.value = 0;
	nextCursor.value = "";
}

function compareCaptures(a, b) {
	return (
		new Date(b.Created) - new Date(a.Created) ||
		a._kind.localeCompare(b._kind) ||
		(a.ID < b.ID ? 1 : a.ID > b.ID ? -1 : 0)
	);
}

async function load(preserveActivity = false) {
	smsMediaRefresh.cancel();
	smsMediaRefreshFailed.value = false;
	openingSMSDetail = false;
	pendingSMSMediaRefresh = false;
	const version = ++requestVersion;
	localCopyNotice.value = "";
	cancelInspection();
	stopAIRequest();
	if (!preserveActivity) newActivity.value = false;
	expandedSearch.value = false;
	searchPages.value = {};
	nextCursor.value = "";
	busy.value = true;
	error.value = "";
	rawRecovery.value = "";
	detail.value = null;
	detailOpen.value = false;
	code.value = "";
	codeError.value = "";
	bodyNotice.value = "";
	resetAIResult();
	inspection.value = null;
	inspectionType.value = "";
	inspectionError.value = "";
	emailView.value = "";
	simulation.value = null;
	simulationError.value = "";
	if ((kind.value === "all" || kind.value === "runs") && !submittedQuery.value) {
		items.value = [];
		total.value = null;
		busy.value = false;
		pendingRefresh = false;
		return;
	}
	if (
		kind.value === "runs" &&
		(!/^[A-Za-z0-9._:-]{1,128}$/.test(submittedQuery.value) || [".", ".."].includes(submittedQuery.value))
	) {
		items.value = [];
		total.value = null;
		error.value = "Enter a valid test run ID (letters, digits, dots, underscores, hyphens, or colons).";
		busy.value = false;
		pendingRefresh = false;
		return;
	}
	try {
		const response =
			kind.value === "runs"
				? await axios.get(path(`/${encodeURIComponent(submittedQuery.value)}/timeline`, "correlations"), {
						params: { cursor: pageCursors.value[pageIndex.value], limit: 50 },
					})
				: await axios.get(
						path("", tagFilter.value ? "messages-by-tag" : kind.value === "all" ? "search" : kind.value),
						{
							params: tagFilter.value
								? { tag: tagFilter.value, cursor: pageCursors.value[pageIndex.value], limit: 50 }
								: kind.value === "all"
									? { query: submittedQuery.value }
									: {
											query: submittedQuery.value,
											cursor: pageCursors.value[pageIndex.value],
											limit: 50,
										},
						},
					);
		if (version !== requestVersion) return;
		if (kind.value === "runs") {
			items.value = response.data.records.map((record) => ({
				ID: record.id,
				_kind: record.kind,
				Subject: record.title,
				Snippet: record.snippet,
				SnippetIsUTF8: record.snippet_is_utf8,
				Schedule: record.schedule,
				Queue: record.queue,
				Created: record.created,
			}));
			total.value = response.data.total;
			nextCursor.value = response.data.next_cursor || "";
		} else if (kind.value === "all") {
			const groups = [
				{ result: response.data.email, type: "messages" },
				{ result: response.data.sms, type: "sms" },
				{ result: response.data.webhooks, type: "webhooks" },
			];
			items.value = groups
				.flatMap(({ result, type }) => result.messages.map((item) => ({ ...item, _kind: type })))
				.sort(compareCaptures);
			total.value = groups.reduce((sum, group) => sum + group.result.total, 0);
			searchPages.value = Object.fromEntries(
				groups.map(({ result, type }) => [type, { total: result.total, next: result.next_cursor || "" }]),
			);
		} else {
			items.value = response.data.messages;
			total.value = response.data.total ?? null;
			nextCursor.value = response.data.next_cursor || "";
		}
	} catch {
		if (version === requestVersion) {
			if (kind.value === "runs") {
				items.value = [];
				total.value = null;
			}
			error.value = "Unable to load captured data.";
		}
	} finally {
		if (version === requestVersion) {
			busy.value = false;
			if (pendingRefresh) {
				pendingRefresh = false;
				if (!detail.value && start.value === 0) load();
				else newActivity.value = true;
			}
		}
	}
}

function refresh() {
	if (kind.value === "runs" && newActivity.value) resetPagination();
	load();
}

async function loadMore(category) {
	if (busy.value || !searchPages.value[category]) return;
	const version = requestVersion;
	const cursor = searchPages.value[category].next;
	if (!cursor) return;
	busy.value = true;
	expandedSearch.value = true;
	error.value = "";
	rawRecovery.value = "";
	try {
		const response = await axios.get(path("", category), {
			params: { query: submittedQuery.value, cursor, limit: 20 },
		});
		if (version !== requestVersion) return;
		const known = new Set(items.value.map((item) => `${item._kind}:${item.ID}`));
		const more = response.data.messages
			.filter((item) => !known.has(`${category}:${item.ID}`))
			.map((item) => ({ ...item, _kind: category }));
		items.value = [...items.value, ...more].sort(compareCaptures);
		searchPages.value[category].total = response.data.total;
		searchPages.value[category].next = response.data.next_cursor || "";
		total.value = Object.values(searchPages.value).reduce((sum, page) => sum + page.total, 0);
	} catch {
		if (version === requestVersion) error.value = "Unable to load more search results.";
	} finally {
		if (version === requestVersion) {
			busy.value = false;
			if (pendingRefresh) {
				pendingRefresh = false;
				newActivity.value = true;
			}
		}
	}
}

function refreshFromLive() {
	if (busy.value || detail.value || start.value > 0 || expandedSearch.value) newActivity.value = true;
	else load();
	if (detailKind.value === "sms" && detail.value?.ID) smsMediaRefresh.request();
	else if (openingSMSDetail) pendingSMSMediaRefresh = true;
}

function stopLive() {
	liveGeneration++;
	clearTimeout(reconnectTimer);
	reconnectTimer = null;
	if (socket) socket.close();
	socket = null;
	live.value = false;
	pendingRefresh = false;
}

function connectLive(environmentID) {
	stopLive();
	const generation = liveGeneration;
	let retryDelay = 1000;
	function connect() {
		if (generation !== liveGeneration) return;
		const url = new URL(
			resolve(`/api/v1/environments/${encodeURIComponent(environmentID)}/events`),
			window.location.href,
		);
		url.protocol = window.location.protocol === "https:" ? "wss:" : "ws:";
		const current = new WebSocket(url);
		socket = current;
		current.onopen = () => {
			if (generation !== liveGeneration) return;
			live.value = true;
			retryDelay = 1000;
			// Recover changes that happened before the socket connected.
			if (busy.value && !detail.value && start.value === 0 && !expandedSearch.value) pendingRefresh = true;
			else refreshFromLive();
		};
		current.onmessage = (event) => {
			if (generation === liveGeneration && event.data === "changed") refreshFromLive();
		};
		current.onerror = () => current.close();
		current.onclose = () => {
			if (generation !== liveGeneration) return;
			live.value = false;
			socket = null;
			reconnectTimer = setTimeout(connect, retryDelay);
			retryDelay = Math.min(retryDelay * 2, 30000);
		};
	}
	connect();
}

async function showSimulatedInbound(id) {
	const environmentID = props.environment.id;
	query.value = "";
	submittedQuery.value = "";
	resetPagination();
	await load();
	if (environmentID !== props.environment.id || kind.value !== "sms") return;
	const item = items.value.find((capture) => capture.ID === id);
	if (item) await show(item);
}

async function showLocalCopy({ id, environment, messageId }) {
	if (environment !== props.environment.id || detailKind.value !== "messages" || detail.value?.ID !== messageId)
		return;
	newActivity.value = true;
	const opening = show({ ID: id, _kind: "messages" });
	const version = requestVersion;
	await opening;
	if (version !== requestVersion || environment !== props.environment.id) return;
	localCopyNotice.value =
		detail.value?.ID === id
			? "Local copy created. The new capture is open."
			: "Local copy created, but its details could not be opened. Refresh the inbox to find it.";
}

function markCopyInterrupted(environment) {
	interruptedCopyEnvironments.value = new Set([...interruptedCopyEnvironments.value, environment]);
}

function dismissCopyInterruption() {
	const environments = new Set(interruptedCopyEnvironments.value);
	environments.delete(props.environment.id);
	interruptedCopyEnvironments.value = environments;
}

async function show(item) {
	smsMediaRefresh.cancel();
	smsMediaRefreshFailed.value = false;
	pendingSMSMediaRefresh = false;
	const version = ++requestVersion;
	localCopyNotice.value = "";
	cancelInspection();
	stopAIRequest();
	detailKind.value = item._kind || kind.value;
	openingSMSDetail = detailKind.value === "sms";
	detail.value = null;
	detailOpen.value = false;
	busy.value = true;
	error.value = "";
	rawRecovery.value = "";
	code.value = "";
	codeError.value = "";
	bodyNotice.value = "";
	resetAIResult();
	inspection.value = null;
	inspectionType.value = "";
	inspectionError.value = "";
	emailView.value = "";
	simulation.value = null;
	simulationError.value = "";
	try {
		const response = await axios.get(path(`/${encodeURIComponent(item.ID)}`, detailKind.value));
		if (version === requestVersion) {
			detail.value = response.data;
			detailOpen.value = true;
			emailView.value = response.data.HTML ? "preview" : "text";
			await nextTick();
			if (version === requestVersion && window.matchMedia("(max-width: 991px)").matches) {
				detailRegion.value?.focus({ preventScroll: true });
				detailRegion.value?.scrollIntoView({ block: "start", behavior: "instant" });
			}
		}
	} catch (requestError) {
		if (version === requestVersion) {
			if (detailKind.value === "messages" && requestError.response?.status === 422) {
				error.value = "This email has too many parts to preview.";
				rawRecovery.value = item.ID;
				await nextTick();
				if (version === requestVersion) {
					errorRegion.value?.focus({ preventScroll: true });
					errorRegion.value?.scrollIntoView({ block: "nearest", behavior: "instant" });
				}
			} else {
				error.value = "Unable to load this record.";
			}
		}
	} finally {
		if (version === requestVersion) {
			busy.value = false;
			openingSMSDetail = false;
			if (pendingSMSMediaRefresh && detailKind.value === "sms" && detail.value?.ID) smsMediaRefresh.request();
			pendingSMSMediaRefresh = false;
		}
	}
}

async function returnToList() {
	const selected = listRegion.value?.querySelector('[aria-pressed="true"]');
	detailOpen.value = false;
	await nextTick();
	if (selected) {
		selected.focus({ preventScroll: true });
		selected.scrollIntoView({ block: "center", behavior: "instant" });
	} else {
		listRegion.value?.scrollIntoView({ block: "start", behavior: "instant" });
	}
}

async function inspect(operation) {
	if (!detail.value || busy.value) return;
	if (inspectionType.value === operation && (inspection.value || inspectionLoading.value)) return;
	cancelInspection();
	const controller = new AbortController();
	inspectionController = controller;
	const version = requestVersion;
	inspectionLoading.value = true;
	emailView.value = "";
	inspection.value = null;
	inspectionType.value = operation;
	inspectionError.value = "";
	try {
		const response = await axios.get(
			path(`/${encodeURIComponent(detail.value.ID)}/${operation}`, detailKind.value),
			{ signal: controller.signal },
		);
		if (version === requestVersion && !controller.signal.aborted) inspection.value = response.data;
	} catch (failure) {
		if (version === requestVersion && !controller.signal.aborted)
			inspectionError.value =
				operation === "image-alternatives" && failure?.response?.status === 503
					? "Image check is busy. Try again shortly."
					: "Unable to inspect this email.";
	} finally {
		if (inspectionController === controller) {
			inspectionController = null;
			inspectionLoading.value = false;
		}
	}
}

function cancelInspection() {
	inspectionController?.abort();
	inspectionController = null;
	inspectionLoading.value = false;
}

function selectEmailView(view) {
	cancelInspection();
	emailView.value = view;
	inspection.value = null;
	inspectionType.value = "";
	inspectionError.value = "";
}

async function requestAI(action) {
	if (!detail.value || busy.value || !selectedProvider.value || !selectedModel.value) return;
	const version = requestVersion;
	resetAIResult();
	const controller = new AbortController();
	aiController = controller;
	busy.value = true;
	aiPending.value = true;
	try {
		const response = await axios.post(
			path(`/${encodeURIComponent(detail.value.ID)}/${action}`, detailKind.value),
			{ provider: selectedProvider.value, model: selectedModel.value },
			{ signal: controller.signal },
		);
		if (version === requestVersion && aiController === controller) {
			aiResult.value = action === "summary" ? response.data.summary : response.data.ideas;
			aiResultType.value = action;
			aiInputTruncated.value = response.data.input_truncated === true;
		}
	} catch (error) {
		if (version === requestVersion && aiController === controller && !controller.signal.aborted) {
			aiError.value =
				error.response?.status === 503 && error.response?.headers?.["retry-after"]
					? "AI is busy. Try again shortly."
					: "Unable to get a response from the selected AI service.";
		}
	} finally {
		if (aiController === controller) {
			aiController = null;
			busy.value = false;
			aiPending.value = false;
		}
	}
}

function stopAIRequest() {
	if (!aiController) return false;
	const controller = aiController;
	aiController = null;
	controller.abort();
	busy.value = false;
	aiPending.value = false;
	return true;
}

async function cancelAIRequest() {
	if (!stopAIRequest()) return;
	const version = requestVersion;
	aiNotice.value = "AI request canceled.";
	await nextTick();
	if (version === requestVersion && !aiController) aiActions.value?.querySelector("button:not([disabled])")?.focus();
}

function resetAIResult() {
	aiResult.value = "";
	aiResultType.value = "";
	aiInputTruncated.value = false;
	aiError.value = "";
	aiPending.value = false;
	aiNotice.value = "";
}

function changeAIProvider() {
	selectedModel.value = "";
	resetAIResult();
}

async function simulate() {
	if (!detail.value || busy.value) return;
	const version = requestVersion;
	busy.value = true;
	simulation.value = null;
	simulationError.value = "";
	try {
		const response = await axios.get(path(`/${encodeURIComponent(detail.value.ID)}/simulation`, detailKind.value));
		if (version === requestVersion) simulation.value = response.data.steps;
	} catch {
		if (version === requestVersion) simulationError.value = "Unable to load the delivery scenario.";
	} finally {
		if (version === requestVersion) busy.value = false;
	}
}

async function remove() {
	if (!detail.value || busy.value || !window.confirm(t("Delete this captured record?"))) return;
	const version = requestVersion;
	busy.value = true;
	error.value = "";
	rawRecovery.value = "";
	try {
		await axios.delete(path(`/${encodeURIComponent(detail.value.ID)}`, detailKind.value));
		if (version === requestVersion) await load();
	} catch {
		if (version === requestVersion) error.value = "Unable to delete this record.";
	} finally {
		if (version === requestVersion) busy.value = false;
	}
}

async function clearSMSBody() {
	if (!detail.value?.Body || detailKind.value !== "sms" || busy.value) return;
	if (!window.confirm(t("Clear this message body? The record will remain. Previously saved copies are not changed.")))
		return;
	const version = requestVersion;
	const id = detail.value.ID;
	busy.value = true;
	bodyNotice.value = "";
	try {
		await axios.delete(path(`/${encodeURIComponent(id)}/body`, "sms"));
		if (version !== requestVersion || detail.value?.ID !== id) return;
		detail.value.Body = "";
		const item = items.value.find((entry) => entry.ID === id && (!entry._kind || entry._kind === "sms"));
		if (item) {
			item.Body = "";
			item.Snippet = "";
		}
		code.value = "";
		codeError.value = "";
		resetAIResult();
		callbackVersion.value++;
		bodyNotice.value = "Message body cleared.";
	} catch {
		if (version === requestVersion)
			bodyNotice.value = "The update could not be confirmed. Refresh before trying again.";
	} finally {
		if (version === requestVersion) {
			busy.value = false;
			await nextTick();
			bodyNoticeRegion.value?.focus({ preventScroll: true });
		}
	}
}

async function findCode() {
	if (!detail.value || busy.value) return;
	busy.value = true;
	code.value = "";
	codeError.value = "";
	const version = requestVersion;
	try {
		const response = await axios.get(path(`/${encodeURIComponent(detail.value.ID)}/otp`, detailKind.value));
		if (version === requestVersion) code.value = response.data.code;
	} catch (err) {
		if (version === requestVersion) {
			switch (err.response?.status) {
				case 409:
					codeError.value = "More than one verification code was found.";
					break;
				case 422:
					codeError.value =
						typeof err.response.data === "string" &&
						err.response.data.trim() === "Unsupported verification code format"
							? "This verification code uses an unsupported format. Check the message for the full code."
							: "This verification code uses unsupported digits.";
					break;
				case 404:
					codeError.value = "No labeled verification code was found.";
					break;
				default:
					codeError.value = "Unable to retrieve the verification code. Try again.";
			}
		}
	} finally {
		if (version === requestVersion) busy.value = false;
	}
}

function selectKind(value) {
	kind.value = value;
	detailKind.value = value;
	tagFilter.value = "";
	submittedQuery.value = query.value.trim();
	resetPagination();
	load();
}

function search() {
	tagFilter.value = "";
	submittedQuery.value = query.value.trim();
	resetPagination();
	load();
}

function filterTag(tag) {
	kind.value = "messages";
	query.value = "";
	submittedQuery.value = "";
	tagFilter.value = tag;
	items.value = [];
	total.value = null;
	resetPagination();
	load();
}

function clearTagFilter() {
	tagFilter.value = "";
	items.value = [];
	total.value = null;
	resetPagination();
	load();
}

function updateTags(tags) {
	if (!detail.value) return;
	detail.value.Tags = tags;
	const item = items.value.find(
		(entry) => entry.ID === detail.value.ID && (!entry._kind || entry._kind === "messages"),
	);
	if (item) item.Tags = tags;
}

function page(change) {
	if (busy.value) return;
	if (change > 0 && nextCursor.value) {
		pageCursors.value = [...pageCursors.value.slice(0, pageIndex.value + 1), nextCursor.value];
		pageIndex.value++;
		start.value = pageIndex.value * 50;
	} else if (change < 0 && pageIndex.value > 0) {
		pageIndex.value--;
		start.value = pageIndex.value * 50;
	} else return;
	load(kind.value === "runs" && newActivity.value);
}

async function loadAIProviders() {
	const version = ++aiRequestVersion;
	const environmentID = props.environment.id;
	aiState.value = "loading";
	aiEnabled.value = false;
	aiProviders.value = [];
	try {
		const response = await axios.get(resolve(`/api/v1/environments/${encodeURIComponent(environmentID)}/ai`));
		if (version !== aiRequestVersion || props.environment.id !== environmentID) return;
		aiProviders.value = response.data.providers || [];
		aiEnabled.value = response.data.enabled && aiProviders.value.length > 0;
		aiState.value = aiEnabled.value ? "ready" : "disabled";
	} catch {
		if (version === aiRequestVersion && props.environment.id === environmentID) aiState.value = "error";
	}
}

watch(
	() => props.environment.id,
	() => {
		query.value = "";
		submittedQuery.value = "";
		tagFilter.value = "";
		resetPagination();
		items.value = [];
		aiEnabled.value = false;
		aiProviders.value = [];
		selectedProvider.value = "";
		selectedModel.value = "";
		const environmentID = props.environment.id;
		loadAIProviders();
		load();
		connectLive(environmentID);
	},
	{ immediate: true },
);
onBeforeUnmount(() => {
	smsMediaRefresh.dispose();
	requestVersion++;
	aiRequestVersion++;
	cancelInspection();
	stopAIRequest();
	stopLive();
});
</script>

<template>
	<section class="card devlab-inbox mt-3" aria-labelledby="inbox-title">
		<div class="card-body">
			<h2 id="inbox-title" class="visually-hidden">{{ t("Captured data") }}</h2>
			<div class="devlab-inbox-toolbar">
				<div class="nav nav-pills devlab-channel-tabs gap-1" role="group" :aria-label="t('Message type')">
					<button
						v-for="tab in [
							{ id: 'all', label: t('All') },
							{ id: 'runs', label: t('Test run') },
							{ id: 'messages', label: t('Email') },
							{ id: 'sms', label: t('SMS') },
							{ id: 'webhooks', label: t('Webhooks') },
						]"
						:key="tab.id"
						class="nav-link"
						:class="{ active: kind === tab.id }"
						:aria-pressed="kind === tab.id"
						@click="selectKind(tab.id)"
					>
						{{ tab.label }}
					</button>
				</div>
				<div class="devlab-inbox-actions">
					<span class="small text-muted devlab-live-state" :class="{ connected: live }">{{
						t(live ? "Live updates on" : "Connecting")
					}}</span>
					<span class="visually-hidden" role="status">{{
						newActivity ? t("New activity available. Refresh to view it.") : ""
					}}</span>
					<button class="btn btn-sm btn-outline-secondary" :disabled="busy" @click="refresh">
						<i class="bi bi-arrow-clockwise" aria-hidden="true"></i>
						{{ t(newActivity ? "New activity · Refresh" : "Refresh") }}
					</button>
				</div>
			</div>
			<SimulatedInboundSMS
				v-if="kind === 'sms' && canDelete"
				:key="environment.id"
				:environment="environment.id"
				@queued="showSimulatedInbound"
			/>
			<form class="devlab-inbox-search d-flex gap-2 mb-3" @submit.prevent="search">
				<label class="visually-hidden" for="project-search">{{ t("Search captured data") }}</label>
				<input
					id="project-search"
					v-model="query"
					class="form-control"
					:maxlength="kind === 'runs' ? 128 : 512"
					:placeholder="t(kind === 'runs' ? 'Test run correlation ID' : 'Search this environment')"
					:dir="kind === 'runs' ? 'ltr' : 'auto'"
				/>
				<button class="btn btn-primary" :disabled="busy">{{ t("Search") }}</button>
			</form>
			<p v-if="tagFilter" class="small devlab-active-tag-filter">
				{{ t("Filtered by tag:") }} <bdi dir="auto">{{ tagFilter }}</bdi>
				<button type="button" class="btn btn-sm btn-link" @click="clearTagFilter">
					{{ t("Clear filter") }}
				</button>
			</p>
			<p v-if="kind === 'messages'" class="small text-muted">
				{{ t("Email search supports filters such as") }} <code dir="ltr">from:</code>,
				<code dir="ltr">subject:</code>, {{ t("and") }} <code dir="ltr">has:attachment</code>.
			</p>
			<p v-if="kind === 'runs'" class="small text-muted">
				{{ t("Find related captures across channels using their shared correlation ID.") }}
				{{ t("Results can change while you browse. Refresh to see new activity.") }}
			</p>
			<OTPNotifications :environment="environment" />
			<p v-if="localCopyNotice" class="small text-muted" role="status">{{ t(localCopyNotice) }}</p>
			<div v-if="copyInterruptedHere" class="alert alert-warning" role="status">
				{{
					t(
						"An interrupted copy request may have completed. Check this environment's inbox before trying again; another attempt creates another copy.",
					)
				}}
				<button type="button" class="btn btn-sm btn-outline-secondary ms-2" @click="dismissCopyInterruption">
					{{ t("I checked the inbox") }}
				</button>
			</div>
			<div v-if="error" ref="errorRegion" class="alert alert-danger" role="alert" tabindex="-1">
				{{ t(error) }}
				<a
					v-if="rawRecovery"
					:href="path(`/${encodeURIComponent(rawRecovery)}/raw?dl=1`, 'messages')"
					class="alert-link ms-2"
					>{{ t("Download raw email") }}</a
				>
			</div>
			<div class="row g-3 devlab-capture-split" :class="{ 'is-detail-open': detailOpen }">
				<div id="project-capture-list" ref="listRegion" class="col-lg-5">
					<p v-if="!busy && !error && !items.length" class="text-muted">
						{{
							t(
								start > 0
									? "No records remain on this page. Use Previous to return."
									: kind === "runs" && !submittedQuery
										? "Enter a test run ID to see its captures."
										: kind === "all" && !submittedQuery
											? "Enter a search term to search all channels."
											: submittedQuery || tagFilter
												? "No matching records."
												: "No captured records yet.",
							)
						}}
						<RouterLink
							v-if="!submittedQuery && !tagFilter && start === 0 && kind !== 'all' && kind !== 'runs'"
							:to="integrationRoute"
							class="btn btn-sm btn-outline-primary d-block mt-2"
						>
							{{ t("View connection guide") }}
						</RouterLink>
					</p>
					<div v-else class="list-group devlab-capture-list">
						<button
							v-for="item in items"
							:key="`${item._kind || kind}:${item.ID}`"
							class="list-group-item list-group-item-action text-start"
							:class="{ active: detail?.ID === item.ID && detailKind === (item._kind || kind) }"
							:aria-pressed="detail?.ID === item.ID && detailKind === (item._kind || kind)"
							aria-controls="project-capture-detail"
							@click="show(item)"
						>
							<strong class="devlab-capture-title text-break" dir="auto">{{
								item.Subject ||
								(item.Method
									? `${item.Method} ${item.Path}`
									: typeof item.From === "object"
										? item.From?.Address
										: item.From ||
											((item._kind || kind) === "sms"
												? t(
														item.MessagingServiceSID
															? "Sender not selected"
															: "Sender not supplied",
													)
												: ""))
							}}</strong>
							<span
								v-if="
									(item._kind || kind) === 'messages' &&
									item.Subject &&
									(item.From?.Name || item.From?.Address)
								"
								class="devlab-capture-sender small text-muted"
								dir="auto"
								><span class="visually-hidden">{{ t("From") }}: </span
								>{{ item.From.Name || item.From.Address }}</span
							>
							<span
								v-if="(item._kind || kind) === 'messages' && emailRecipients(item)"
								class="devlab-capture-recipient small text-muted"
								>{{ t("To") }}: <bdi>{{ emailRecipients(item) }}</bdi></span
							>
							<span v-if="kind === 'all' || kind === 'runs'" class="d-block small text-muted">{{
								t(item._kind === "messages" ? "Email" : item._kind === "sms" ? "SMS" : "Webhook")
							}}</span>
							<span
								v-if="(item._kind || kind) === 'sms' && item.Direction === 'inbound'"
								class="d-block small text-muted"
								>{{ t("Simulated incoming SMS") }}</span
							>
							<span
								v-if="(item._kind || kind) === 'sms' && item.ForcedMMS"
								class="d-block small text-muted"
							>
								{{ t("Requested as MMS") }}
							</span>
							<SMSScheduleStatus
								v-if="(item._kind || kind) === 'sms'"
								:schedule="item.Schedule || null"
							/>
							<SMSQueueStatus v-if="(item._kind || kind) === 'sms'" :queue="item.Queue || null" />
							<span
								v-if="
									(item._kind || kind) === 'webhooks' &&
									!canDisplayWebhookText(item.Snippet, item.SnippetIsUTF8)
								"
								class="small text-muted"
								>{{ t("Preview unavailable") }}</span
							>
							<span v-else class="devlab-capture-snippet small text-break" dir="auto">{{
								item.Snippet || item.Body
							}}</span>
							<span
								v-if="(item._kind || kind) === 'sms' && item.MediaCount"
								class="d-block small text-muted"
							>
								<i class="bi bi-paperclip" aria-hidden="true"></i> {{ t("Media links") }} ·
								{{ item.MediaCount }}
							</span>
							<span class="d-block small opacity-75">{{
								new Date(item.Created).toLocaleString(
									locale === "ar" ? "ar-SA-u-ca-gregory" : undefined,
								)
							}}</span>
						</button>
					</div>
					<div v-if="kind !== 'all'" class="d-flex align-items-center gap-2 mt-3">
						<button
							class="btn btn-sm btn-outline-secondary"
							:disabled="busy || start === 0"
							@click="page(-50)"
						>
							{{ t("Previous") }}
						</button>
						<button
							class="btn btn-sm btn-outline-secondary"
							:disabled="busy || !nextCursor"
							@click="page(50)"
						>
							{{ t("Next") }}
						</button>
						<span v-if="total !== null" class="small text-muted">{{
							t("Results: {count}", { count: total })
						}}</span>
					</div>
					<div v-else-if="total !== null" class="mt-3">
						<p class="small text-muted mb-2">
							{{
								t("Loaded {shown} results; last reported total: {total}.", {
									shown: items.length,
									total,
								})
							}}
						</p>
						<template
							v-for="category in [
								{ id: 'messages', label: t('Email') },
								{ id: 'sms', label: t('SMS') },
								{ id: 'webhooks', label: t('Webhooks') },
							]"
							:key="category.id"
						>
							<button
								v-if="searchPages[category.id]?.next"
								class="btn btn-sm btn-outline-secondary me-2 mb-2"
								:disabled="busy"
								@click="loadMore(category.id)"
							>
								{{ t("Load more {category}", { category: category.label }) }}
							</button>
						</template>
					</div>
				</div>
				<div
					id="project-capture-detail"
					ref="detailRegion"
					class="col-lg-7"
					role="region"
					tabindex="-1"
					:aria-label="t('Selected record details')"
				>
					<p class="visually-hidden" role="status">
						{{ detail ? t("Record selected. Details are available after the list.") : "" }}
					</p>
					<div v-if="detail" class="devlab-record-detail h-100 overflow-auto">
						<button
							type="button"
							class="btn btn-link d-lg-none p-0 mb-3"
							aria-controls="project-capture-list"
							@click="returnToList"
						>
							{{ t("Back to captures") }}
						</button>
						<template v-if="detailKind === 'messages'">
							<div class="d-flex flex-wrap align-items-start justify-content-between gap-2 mb-2">
								<h3 class="h6 text-break mb-0" dir="auto">{{ detail.Subject || t("(No subject)") }}</h3>
								<a
									:href="path(`/${encodeURIComponent(detail.ID)}/raw?dl=1`, detailKind)"
									class="btn btn-sm btn-outline-secondary"
									>{{ t("Download raw email") }}</a
								>
							</div>
							<ScopedEmailMetadata :message="detail" />
							<ScopedEmailTags
								:key="`${environment.id}:${detail.ID}`"
								:environment-id="environment.id"
								:message-id="detail.ID"
								:tags="detail.Tags || []"
								:unavailable="detail.CaptureTagsUnavailable"
								:can-write="canDelete"
								@updated="updateTags"
								@filter="filterTag"
							/>
							<EmailCaptureMetadata
								:metadata="detail.CaptureMetadata"
								:unavailable="detail.CaptureMetadataUnavailable"
							/>
							<LocalEmailCopy
								v-if="canDelete"
								:key="`${environment.id}:${detail.ID}`"
								:environment="environment.id"
								:message-id="detail.ID"
								@created="showLocalCopy"
								@interrupted="markCopyInterrupted"
							/>
							<SimulatedIncomingEmail
								v-if="canDelete"
								:key="`${environment.id}:${detail.ID}`"
								:environment="environment.id"
								:message-id="detail.ID"
								:initial-recipient="detail.To?.[0]?.Address || ''"
								@queued="callbackVersion++"
							/>
							<SimulatedEmailEvents
								v-if="canDelete"
								:key="`${environment.id}:${detail.ID}`"
								:environment="environment.id"
								:message-id="detail.ID"
								:initial-recipient="detail.To?.[0]?.Address || ''"
								@queued="callbackVersion++"
							/>
							<section v-for="group in emailFiles" :key="group.label" class="devlab-email-files mb-3">
								<h4 class="h6">
									{{ t(group.label) }} <span class="text-muted">({{ group.parts.length }})</span>
								</h4>
								<ul class="list-unstyled mb-0">
									<li
										v-for="attachment in group.parts"
										:key="attachment.PartID"
										class="d-flex gap-2 align-items-baseline"
									>
										<i class="bi bi-paperclip" aria-hidden="true"></i>
										<a
											class="text-break"
											:href="
												path(
													`/${encodeURIComponent(detail.ID)}/part/${encodeURIComponent(attachment.PartID)}`,
													'messages',
												)
											"
											><bdi dir="auto">{{
												attachment.FileName || attachment.ContentID || t("Attachment")
											}}</bdi></a
										>
										<span class="small text-muted text-nowrap">{{
											getFileSize(attachment.Size)
										}}</span>
									</li>
								</ul>
							</section>
							<div
								class="nav nav-pills devlab-email-tabs devlab-inspection-actions gap-1 mb-3"
								role="group"
								:aria-label="t('Email view')"
							>
								<button
									v-for="view in [
										...(detail.HTML ? [{ id: 'preview', label: 'Preview' }] : []),
										...(detail.Text || !detail.HTML ? [{ id: 'text', label: 'Plain text' }] : []),
										...(detail.HTML ? [{ id: 'source', label: 'HTML source' }] : []),
										...(detail.AMPSource != null || detail.AMPSourceUnavailable
											? [{ id: 'amp-source', label: 'AMP source' }]
											: []),
									]"
									:key="view.id"
									type="button"
									class="nav-link"
									:class="{ active: emailView === view.id }"
									:disabled="busy"
									:aria-pressed="emailView === view.id"
									@click="selectEmailView(view.id)"
								>
									{{ t(view.label) }}
								</button>
								<button
									v-for="tool in [
										{ id: 'headers', label: 'Headers' },
										{ id: 'links', label: 'Web addresses' },
										...(detail.HTML
											? [{ id: 'image-alternatives', label: 'Image text alternatives' }]
											: []),
										...(detail.HTML ? [{ id: 'html-check', label: 'HTML check' }] : []),
									]"
									:key="tool.id"
									type="button"
									class="nav-link"
									:class="{ active: inspectionType === tool.id }"
									:disabled="busy"
									:aria-pressed="inspectionType === tool.id"
									@click="inspect(tool.id)"
								>
									{{ t(tool.label) }}
								</button>
							</div>
							<p
								v-if="inspectionLoading && inspectionType && !inspection && !inspectionError"
								class="small text-muted mt-2"
								role="status"
							>
								{{
									t(
										inspectionType === "headers"
											? "Loading headers…"
											: inspectionType === "links"
												? "Loading addresses…"
												: inspectionType === "image-alternatives"
													? "Checking image alternatives…"
													: "Checking HTML…",
									)
								}}
							</p>
							<ScopedEmailInspection
								v-if="inspection"
								:key="`${detail.ID}:${inspectionType}`"
								:type="inspectionType"
								:result="inspection"
							/>
							<div v-if="inspectionError" class="mt-2">
								<p class="small text-danger mb-2" role="status">{{ t(inspectionError) }}</p>
								<button
									type="button"
									class="btn btn-sm btn-outline-secondary"
									@click="inspect(inspectionType)"
								>
									{{ t("Try again") }}
								</button>
							</div>
							<ScopedEmailBody
								v-show="emailView"
								:key="detail.ID"
								:view="emailView"
								:html="detail.HTML"
								:text="detail.Text"
								:text-generated="detail.TextIsGenerated === true"
								:amp-source="detail.AMPSource || ''"
								:amp-unavailable="detail.AMPSourceUnavailable === true"
								:parts="emailParts"
								:part-prefix="path(`/${encodeURIComponent(detail.ID)}/part/`, 'messages')"
							/>
						</template>
						<template v-else-if="detailKind === 'sms'">
							<SMSScheduleStatus :schedule="detail.Schedule || null" />
							<SMSQueueStatus :queue="detail.Queue || null" detailed />
							<p v-if="detail.Direction === 'inbound'" class="small text-muted mb-2">
								{{ t("Simulated incoming SMS") }}
							</p>
							<h3 class="h6">
								<bdi v-if="detail.From" dir="ltr">{{ detail.From }}</bdi>
								<span v-else>{{
									t(detail.MessagingServiceSID ? "Sender not selected" : "Sender not supplied")
								}}</span>
								<span aria-hidden="true"> → </span><bdi dir="ltr">{{ detail.To }}</bdi>
							</h3>
							<p class="small text-muted text-break mb-2">
								{{ t("Message ID") }}: <bdi dir="ltr">{{ detail.ID }}</bdi>
							</p>
							<p v-if="detail.MessagingServiceSID" class="small text-muted mb-2">
								{{ t("Messaging Service ID") }}: <bdi dir="ltr">{{ detail.MessagingServiceSID }}</bdi>
							</p>
							<p v-if="detail.ForcedMMS" class="small text-muted mb-2">{{ t("Requested as MMS") }}</p>
							<p class="devlab-sms-body mb-0" dir="auto">{{ detail.Body }}</p>
							<SMSFeedback :feedback="detail.Feedback || ''" />
							<SimulatedSMSStatus
								v-if="canDelete && detail.Direction !== 'inbound' && !detail.Schedule"
								:key="`${environment.id}:${detail.ID}`"
								:environment="environment.id"
								:message-id="detail.ID"
								:initial-account="detail.AccountSID || ''"
								@queued="callbackVersion++"
							/>
							<button
								v-if="canDelete && detail.Body"
								type="button"
								class="btn btn-sm btn-outline-secondary mt-2"
								:disabled="busy"
								@click="clearSMSBody"
							>
								{{ t("Clear message body") }}
							</button>
							<p
								v-if="bodyNotice"
								ref="bodyNoticeRegion"
								class="small mt-2 mb-0"
								role="status"
								tabindex="-1"
							>
								{{ t(bodyNotice) }}
							</p>
							<p v-if="smsMediaRefreshFailed" class="small mt-2 mb-0" role="status">
								{{ t("Media links could not be refreshed.") }}
								<button type="button" class="btn btn-sm btn-link" @click="smsMediaRefresh.request()">
									{{ t("Try again") }}
								</button>
							</p>
							<SMSMediaLinks
								:urls="detail.MediaURLs || []"
								:declared-types="detail.DeclaredMediaContentTypes || []"
							/>
						</template>
						<template v-else>
							<ScopedWebhookDetail
								:message="detail"
								:body-url="path(`/${encodeURIComponent(detail.ID)}/body`, 'webhooks')"
								:assertion-url="path(`/${encodeURIComponent(detail.ID)}/assert-json`, 'webhooks')"
								:schema-assertion-url="
									path(`/${encodeURIComponent(detail.ID)}/assert-schema`, 'webhooks')
								"
								:hmac-assertion-url="path(`/${encodeURIComponent(detail.ID)}/assert-hmac`, 'webhooks')"
								:header-assertion-url="
									path(`/${encodeURIComponent(detail.ID)}/assert-header`, 'webhooks')
								"
							/>
							<ScopedWebhookReplay
								v-if="canDelete"
								:key="`${environment.id}-${detail.ID}`"
								:url="path(`/${encodeURIComponent(detail.ID)}/replay`, 'webhooks')"
							/>
						</template>
						<div v-if="detailKind !== 'webhooks'" class="mt-3">
							<button class="btn btn-sm btn-outline-secondary" :disabled="busy" @click="findCode">
								{{ t("Find verification code") }}
							</button>
							<p v-if="code" class="mt-2 mb-0" role="status">
								{{ t("Verification code:") }} <code dir="ltr">{{ code }}</code>
							</p>
							<p v-if="codeError" class="small text-muted mt-2 mb-0" role="status">{{ t(codeError) }}</p>
							<button class="btn btn-sm btn-outline-secondary ms-2" :disabled="busy" @click="simulate">
								{{ t("Show delivery scenario") }}
							</button>
							<div v-if="simulation" class="small mt-2" role="status">
								<p class="text-muted mb-1">
									{{ t("Preview only; displaying this sequence does not send a callback.") }}
								</p>
								<ol class="mb-0">
									<li v-for="(step, index) in simulation" :key="index">
										{{ step.status
										}}<span v-if="step.error_code">
											· {{ step.error_code }} {{ step.error_message }}</span
										>
									</li>
								</ol>
							</div>
							<p v-if="simulationError" class="small text-danger mt-2 mb-0" role="status">
								{{ t(simulationError) }}
							</p>
						</div>
						<ScopedCallbackReport
							v-if="detailKind === 'sms' || detailKind === 'messages'"
							:key="`${detailKind}-${detail.ID}-${callbackVersion}`"
							:kind="detailKind === 'messages' ? 'email' : 'sms'"
							:url="path(`/${encodeURIComponent(detail.ID)}/callback`, detailKind)"
						/>
						<div v-if="aiEnabled" class="mt-3 border-top pt-3">
							<label class="form-label small" for="ai-provider">{{ t("AI provider") }}</label>
							<select
								id="ai-provider"
								v-model="selectedProvider"
								class="form-select form-select-sm mb-2"
								:disabled="busy"
								@change="changeAIProvider"
							>
								<option disabled value="">{{ t("Select an approved provider") }}</option>
								<option
									v-for="provider in aiProviders"
									:key="provider.id"
									:value="provider.id"
									dir="auto"
								>
									{{ provider.name }} ({{ provider.type }})
								</option>
							</select>
							<label class="form-label small" for="ai-model">{{ t("AI model") }}</label>
							<select
								id="ai-model"
								v-model="selectedModel"
								class="form-select form-select-sm mb-2"
								:disabled="busy || !aiProvider"
								@change="resetAIResult"
							>
								<option disabled value="">{{ t("Select an approved model") }}</option>
								<option
									v-for="model in aiProvider?.models || []"
									:key="model.id"
									:value="model.id"
									dir="auto"
								>
									{{ model.name }}
								</option>
							</select>
							<p class="small text-muted">
								<span v-if="aiProvider"
									>{{ t("Destination") }}: <bdi dir="ltr">{{ aiProvider.destination }}</bdi
									>.
								</span>
								{{
									t(
										detailKind === "messages"
											? "This sends the email subject and text body (or text extracted from HTML) to the selected provider."
											: detailKind === "sms"
												? "This sends the SMS body to the selected provider."
												: "This sends the webhook method, path and body to the selected provider.",
									)
								}}
								{{
									t(
										"Attachments, webhook headers and query strings are excluded. AI responses may be inaccurate. Test ideas are suggestions and are not run automatically.",
									)
								}}
								{{ t("The provider may keep processing data already sent, even if you cancel.") }}
							</p>
							<p class="small text-muted">
								{{ t("Long captures are limited to the first 16 KiB of selected content.") }}
							</p>
							<div ref="aiActions" class="d-flex flex-wrap gap-2">
								<button
									class="btn btn-sm btn-outline-primary"
									:disabled="busy || !selectedProvider || !selectedModel"
									@click="requestAI('summary')"
								>
									{{ t("Summarize with AI") }}
								</button>
								<button
									class="btn btn-sm btn-outline-primary"
									:disabled="busy || !selectedProvider || !selectedModel"
									@click="requestAI('test-ideas')"
								>
									{{ t("Suggest test ideas") }}
								</button>
								<button
									v-if="aiPending"
									type="button"
									class="btn btn-sm btn-outline-secondary"
									@click="cancelAIRequest"
								>
									{{ t("Cancel AI request") }}
								</button>
							</div>
							<p class="small text-muted mb-0" :class="{ 'mt-2': aiPending || aiNotice }" role="status">
								{{ aiPending ? t("Contacting the selected AI service…") : aiNotice ? t(aiNotice) : "" }}
							</p>
							<div v-if="aiResult" class="mt-3" role="status">
								<strong>{{
									t(aiResultType === "summary" ? "AI summary" : "Test ideas — review before use")
								}}</strong>
								<p v-if="aiInputTruncated" class="small text-warning-emphasis mb-1">
									{{
										t("Only part of this capture was sent to the AI. The result may miss details.")
									}}
								</p>
								<p class="text-break mb-0" style="white-space: pre-wrap" dir="auto">{{ aiResult }}</p>
							</div>
							<p v-if="aiError" class="small text-danger-emphasis mt-2 mb-0" role="status">
								{{ t(aiError) }}
							</p>
						</div>
						<div v-else-if="aiState !== 'loading'" class="mt-3 border-top pt-3">
							<strong class="small">{{ t("AI assistance") }}</strong>
							<p class="small text-muted mb-2" role="status">
								{{
									t(
										aiState === "error"
											? "Unable to load AI options. Try again."
											: "No AI provider is configured. Ask an administrator to add one.",
									)
								}}
							</p>
							<button
								v-if="aiState === 'error'"
								type="button"
								class="btn btn-sm btn-outline-secondary"
								@click="loadAIProviders"
							>
								{{ t("Try again") }}
							</button>
							<RouterLink
								v-else-if="canManageAi"
								to="/settings/ai"
								class="btn btn-sm btn-outline-primary"
								>{{ t("Configure AI providers") }}</RouterLink
							>
						</div>
						<button
							v-if="canDelete"
							class="btn btn-sm btn-outline-danger mt-3"
							:disabled="busy"
							@click="remove"
						>
							{{ t("Delete record") }}
						</button>
					</div>
					<div v-else-if="items.length" class="devlab-record-empty">
						<i class="bi bi-inbox" aria-hidden="true"></i>
						<p>{{ t("Select a record to inspect its content and test details.") }}</p>
					</div>
				</div>
			</div>
		</div>
	</section>
</template>
