<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from "vue";
import axios from "axios";
import {
	Activity,
	ArrowLeft,
	ArrowLeftRight,
	ArrowRight,
	Check,
	ChevronDown,
	ChevronLeft,
	ChevronRight,
	Clipboard,
	ExternalLink,
	GitBranch,
	Inbox,
	KeyRound,
	Layers,
	Mail,
	MessageSquareText,
	Paperclip,
	Plus,
	Radio,
	RefreshCw,
	Search,
	Send,
	ShieldCheck,
	Signpost,
	Smartphone,
	Sparkles,
	Trash2,
	TriangleAlert,
} from "lucide-vue-next";
import { createCoalescedRefresh } from "../composables/coalescedRefresh";
import { useCommon } from "../composables/useCommon";
import { canDisplayWebhookText } from "../composables/webhookText";
import ConfirmDialog from "./ConfirmDialog.vue";
import ScopedEmailBody from "./ScopedEmailBody.vue";
import ScopedEmailInspection from "./ScopedEmailInspection.vue";
import ScopedEmailMetadata from "./ScopedEmailMetadata.vue";
import ScopedEmailTags from "./ScopedEmailTags.vue";
import EmailCaptureMetadata from "./EmailCaptureMetadata.vue";
import EmailUnsubscribe from "./EmailUnsubscribe.vue";
import EmailTrackingSettings from "./EmailTrackingSettings.vue";
import EmailDeliverySecurity from "./EmailDeliverySecurity.vue";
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
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Badge } from "@/components/ui/badge";
import { Skeleton } from "@/components/ui/skeleton";
import { Label } from "@/components/ui/label";
import { Kbd } from "@/components/ui/kbd";
import { buttonVariants } from "@/components/ui/button";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { SimpleTooltip } from "@/components/ui/tooltip";
import { Avatar, AvatarFallback } from "@/components/ui/avatar";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Empty, EmptyContent, EmptyDescription, EmptyMedia, EmptyTitle } from "@/components/ui/empty";
import CaptureSearchFilters from "./CaptureSearchFilters.vue";
import CaptureFilterChips from "./CaptureFilterChips.vue";
import { adaptSearchQuery } from "../composables/searchQuery";
import { locale, t } from "../stores/locale";
import { mailbox } from "../stores/mailbox";

function isUnreadCapture(item, channelKind) {
	const k = item._kind || channelKind;
	return (k === "messages" || k === "sms" || k === "webhooks") && item.Read === false;
}

const selectClass =
	"flex h-8 w-full rounded-md border border-input bg-transparent px-3 py-1 text-sm shadow-xs outline-none transition-[color,box-shadow,border-color] duration-150 ease-out focus-visible:border-ring focus-visible:ring-2 focus-visible:ring-ring/40 disabled:cursor-not-allowed disabled:opacity-50";

const props = defineProps({
	environment: { type: Object, required: true },
	canDelete: { type: Boolean, default: false },
	canManageAi: { type: Boolean, default: false },
	integrationRoute: { type: Object, required: true },
	/** Rail channel: email | sms | webhooks | runs — locks the inbox to one page. */
	channel: { type: String, default: "email" },
});
const { resolve, getFileSize } = useCommon();
function kindFromChannel(channel) {
	switch (channel) {
		case "sms":
			return "sms";
		case "webhooks":
			return "webhooks";
		case "runs":
			return "runs";
		default:
			return "messages";
	}
}
const kind = ref(kindFromChannel(props.channel));
const detailKind = ref("messages");
const query = ref("");
const submittedQuery = ref("");
const sort = ref("newest");
// Date and time operators resolve in the configured search zone; cursors are bound to it.
const searchTimezone = computed(() => mailbox.timeZone || "UTC");
const filterableKinds = ["messages", "sms", "webhooks"];
const filterableKind = computed(() => filterableKinds.includes(kind.value));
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
const readerTab = ref("preview");
const simulateInboundOpen = ref(false);
const simulateSmsStatusOpen = ref(false);
const simulateEmailEventsOpen = ref(false);
const simulateIncomingEmailOpen = ref(false);

function onSimulationQueued() {
	simulateSmsStatusOpen.value = false;
	simulateEmailEventsOpen.value = false;
	simulateIncomingEmailOpen.value = false;
	callbackVersion.value++;
}
const emailBodyViews = ["preview", "text", "source", "amp-source"];
const checkOperations = ["links", "image-alternatives", "html-check"];
const readerTabs = computed(() => {
	const record = detail.value;
	if (!record) return [];
	if (detailKind.value === "messages") {
		return [
			...(record.HTML ? [{ id: "preview", label: "Preview" }] : []),
			...(record.Text || !record.HTML ? [{ id: "text", label: "Plain text" }] : []),
			...(record.HTML ? [{ id: "source", label: "HTML source" }] : []),
			...(record.AMPSource != null || record.AMPSourceUnavailable
				? [{ id: "amp-source", label: "AMP source" }]
				: []),
			{ id: "headers", label: "Headers" },
			{ id: "checks", label: "Checks" },
			...(emailParts.value.length ? [{ id: "files", label: "Attachments", count: emailParts.value.length }] : []),
			{ id: "activity", label: "Activity" },
			{ id: "details", label: "Details" },
			{ id: "ai", label: "AI" },
		];
	}
	if (detailKind.value === "sms") {
		return [
			{ id: "message", label: "Message" },
			{ id: "delivery", label: "Delivery" },
			{ id: "details", label: "Details" },
			{ id: "ai", label: "AI" },
		];
	}
	return [
		{ id: "request", label: "Request" },
		...(props.canDelete ? [{ id: "replay", label: "Replay" }] : []),
		{ id: "ai", label: "AI" },
	];
});
const senderInitial = computed(() => {
	const from = detail.value?.From;
	const source = (typeof from === "object" ? from?.Name || from?.Address : from) || "";
	return source.trim().charAt(0).toUpperCase() || "?";
});
const smsBodyLength = computed(() => (detail.value?.Body ? [...detail.value.Body].length : 0));
function formatDateTime(value) {
	const date = new Date(value);
	if (!value || Number.isNaN(date.getTime())) return "";
	return new Intl.DateTimeFormat(locale.value === "ar" ? "ar-SA-u-ca-gregory" : undefined, {
		dateStyle: "medium",
		timeStyle: "short",
	}).format(date);
}
function defaultReaderTab(record, recordKind) {
	if (recordKind === "messages") return record?.HTML ? "preview" : "text";
	if (recordKind === "sms") return "message";
	return "request";
}
function selectReaderTab(tab) {
	readerTab.value = tab;
	if (detailKind.value !== "messages") return;
	if (emailBodyViews.includes(tab)) selectEmailView(tab);
	else if (tab === "headers") inspect("headers");
	else if (tab === "checks" && !checkOperations.includes(inspectionType.value)) inspect("links");
}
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
const canCopy = typeof navigator.clipboard?.writeText === "function";
const copiedCaptureID = ref("");
const searchPlaceholder = computed(() => {
	if (kind.value === "runs") return t("Test run correlation ID");
	if (kind.value === "messages") return t("Search — from:, subject:, has:attachment");
	if (kind.value === "sms") return t("Search — from:, to:, body:, is:inbound");
	if (kind.value === "webhooks") return t("Search — method:, path:, header:, body:");
	return t("Search this environment");
});
const newActivity = ref(false);
const listLoadError = computed(
	() => error.value === "Unable to load captured data." || error.value === "Unable to load more search results.",
);
const listEmptyState = computed(() => {
	if (start.value > 0) return "page-empty";
	if (kind.value === "runs" && !submittedQuery.value) return "runs-prompt";
	if (kind.value === "all" && !submittedQuery.value) return "all-prompt";
	if (submittedQuery.value || tagFilter.value) return "search-empty";
	return "empty";
});
const channelLocked = computed(() => ["email", "sms", "webhooks", "runs"].includes(props.channel));
const channelTabs = computed(() =>
	channelLocked.value
		? []
		: [
				{ id: "all", channel: "all", label: t("All"), icon: Layers },
				{ id: "runs", channel: "runs", label: t("Test run"), icon: GitBranch },
				{ id: "messages", channel: "email", label: t("Email"), icon: Mail },
				{ id: "sms", channel: "sms", label: t("SMS"), icon: MessageSquareText },
				{ id: "webhooks", channel: "webhooks", label: t("Webhooks"), icon: ArrowLeftRight },
			],
);
const inboxChannel = computed(() => {
	switch (kind.value) {
		case "messages":
			return "email";
		case "sms":
			return "sms";
		case "webhooks":
			return "webhooks";
		case "runs":
			return "runs";
		default:
			return "all";
	}
});
const timelineActive = computed(() => kind.value === "runs" && Boolean(submittedQuery.value));
const listEmptyTitle = computed(() => {
	switch (listEmptyState.value) {
		case "page-empty":
			return "No records remain on this page. Use Previous to return.";
		case "runs-prompt":
			return "Enter a test run ID to see its captures.";
		case "all-prompt":
			return "Enter a search term to search all channels.";
		case "search-empty":
			return "No matching records.";
		default:
			if (kind.value === "sms") return "No SMS captures yet.";
			if (kind.value === "webhooks") return "No webhook captures yet.";
			return "No captured records yet.";
	}
});
const listEmptyHint = computed(() => {
	switch (listEmptyState.value) {
		case "empty":
			if (kind.value === "sms") {
				return "Connect an application to this environment to start capturing SMS.";
			}
			if (kind.value === "webhooks") {
				return "Connect an application to this environment to start capturing webhooks.";
			}
			return "Connect an application to this environment to start capturing email, SMS, or webhooks.";
		case "search-empty":
			return "Try a different search term, or clear the query to browse recent captures.";
		case "all-prompt":
			return "Search across email, SMS, and webhooks for this environment.";
		case "runs-prompt":
			return "Use the correlation ID shared by related captures.";
		default:
			return "";
	}
});
const listEmptyIcon = computed(() => {
	if (
		listEmptyState.value === "search-empty" ||
		listEmptyState.value === "all-prompt" ||
		listEmptyState.value === "runs-prompt"
	) {
		return Search;
	}
	if (listEmptyState.value === "empty") {
		if (kind.value === "messages") return Mail;
		if (kind.value === "sms") return MessageSquareText;
		if (kind.value === "webhooks") return ArrowLeftRight;
	}
	return Inbox;
});
const showConnectionGuide = computed(
	() =>
		!submittedQuery.value && !tagFilter.value && start.value === 0 && kind.value !== "all" && kind.value !== "runs",
);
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
									? { query: submittedQuery.value, timezone: searchTimezone.value }
									: {
											query: submittedQuery.value,
											cursor: pageCursors.value[pageIndex.value],
											limit: 50,
											timezone: searchTimezone.value,
											...(sort.value !== "newest" && { sort: sort.value }),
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
			params: { query: submittedQuery.value, cursor, limit: 20, timezone: searchTimezone.value },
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
	simulateInboundOpen.value = false;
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

async function copyCaptureID(id) {
	copiedCaptureID.value = "";
	if (!canCopy || !id) return;
	try {
		await navigator.clipboard.writeText(id);
		copiedCaptureID.value = id;
		window.setTimeout(() => {
			if (copiedCaptureID.value === id) copiedCaptureID.value = "";
		}, 1500);
	} catch {
		copiedCaptureID.value = "";
	}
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
	simulateSmsStatusOpen.value = false;
	simulateEmailEventsOpen.value = false;
	simulateIncomingEmailOpen.value = false;
	try {
		const response = await axios.get(path(`/${encodeURIComponent(item.ID)}`, detailKind.value));
		if (version === requestVersion) {
			detail.value = response.data;
			if (item.Read === false) item.Read = true;
			detailOpen.value = true;
			emailView.value = response.data.HTML ? "preview" : "text";
			readerTab.value = defaultReaderTab(response.data, detailKind.value);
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

const deleteConfirmOpen = ref(false);

function requestRemove() {
	if (!detail.value || busy.value) return;
	deleteConfirmOpen.value = true;
}

async function remove() {
	if (!detail.value || busy.value) return;
	deleteConfirmOpen.value = false;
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
	const previous = kind.value;
	kind.value = value;
	detailKind.value = value;
	// "Largest" means a different size on each channel, so orders do not carry over.
	sort.value = "newest";
	tagFilter.value = "";
	if (previous !== value && filterableKinds.includes(previous) && filterableKinds.includes(value)) {
		query.value = adaptSearchQuery(query.value.trim(), previous, value);
	}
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

function applySearch({ query: next = "", sort: order = sort.value } = {}) {
	query.value = next;
	sort.value = order;
	search();
}

function applyFilterQuery(next) {
	applySearch({ query: next });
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

watch(searchTimezone, () => {
	resetPagination();
	load();
});

watch(
	() => props.channel,
	(channel) => {
		const next = kindFromChannel(channel);
		if (kind.value === next) return;
		selectKind(next);
	},
);

watch(
	() => props.environment.id,
	() => {
		kind.value = kindFromChannel(props.channel);
		detailKind.value = kind.value;
		query.value = "";
		submittedQuery.value = "";
		sort.value = "newest";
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

function focusInboxSearch(event) {
	if (event.key !== "/" || event.metaKey || event.ctrlKey || event.altKey) return;
	const target = event.target;
	if (target instanceof HTMLElement) {
		const tag = target.tagName;
		if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || target.isContentEditable) return;
	}
	event.preventDefault();
	document.getElementById("project-search")?.focus?.();
}

onMounted(() => {
	window.addEventListener("keydown", focusInboxSearch);
});

onBeforeUnmount(() => {
	window.removeEventListener("keydown", focusInboxSearch);
	smsMediaRefresh.dispose();
	requestVersion++;
	aiRequestVersion++;
	cancelInspection();
	stopAIRequest();
	stopLive();
});
</script>

<template>
	<section
		class="devlab-inbox"
		:aria-label="t({ email: 'Email', sms: 'SMS', webhooks: 'Webhooks', runs: 'Test run' }[channel] || 'Email')"
	>
		<div class="devlab-inbox-body">
			<div class="devlab-inbox-toolbar">
				<div
					v-if="channelTabs.length"
					class="devlab-segmented devlab-channel-tabs"
					role="group"
					:aria-label="t('Channels')"
					data-inbox-channels
					:data-inbox-channel="inboxChannel"
				>
					<button
						v-for="tab in channelTabs"
						:key="tab.id"
						type="button"
						:aria-pressed="kind === tab.id"
						:data-channel="tab.channel"
						@click="selectKind(tab.id)"
					>
						<component :is="tab.icon" class="size-4 shrink-0" aria-hidden="true" />
						{{ tab.label }}
					</button>
				</div>
				<div
					v-else
					class="sr-only"
					data-inbox-channels
					:data-inbox-channel="inboxChannel"
					:aria-label="t('Channels')"
				>
					{{ t({ email: "Email", sms: "SMS", webhooks: "Webhooks", runs: "Test run" }[channel] || "Email") }}
				</div>
				<form
					class="devlab-inbox-search"
					:data-inbox-timeline-search="kind === 'runs' ? 'correlation' : undefined"
					@submit.prevent="search"
				>
					<label class="sr-only" for="project-search">{{ t("Search") }}</label>
					<div class="devlab-inbox-search-field">
						<Search class="size-3.5 text-muted-foreground" aria-hidden="true" />
						<Input
							id="project-search"
							v-model="query"
							class="devlab-inbox-search-input pe-10"
							:maxlength="kind === 'runs' ? 128 : 512"
							:placeholder="searchPlaceholder"
							:dir="kind === 'runs' ? 'ltr' : 'auto'"
							:data-inbox-timeline-input="kind === 'runs' ? 'correlation' : undefined"
							autocomplete="off"
							name="inbox-search"
							spellcheck="false"
						/>
						<Kbd class="pointer-events-none absolute end-2 top-1/2 hidden -translate-y-1/2 sm:inline-flex"
							>/</Kbd
						>
					</div>
					<Button type="submit" variant="secondary" size="sm" :disabled="busy">{{ t("Search") }}</Button>
					<CaptureSearchFilters
						v-if="filterableKind"
						:environment-id="environment.id"
						:channel="kind"
						:query="submittedQuery"
						:sort="sort"
						:timezone="searchTimezone"
						data-inbox-email-filters
						@apply="applySearch"
					/>
				</form>
				<div class="devlab-inbox-actions">
					<span class="sr-only" role="status" aria-live="polite">{{
						newActivity ? t("New activity available. Refresh to view it.") : ""
					}}</span>
					<Button
						:variant="newActivity ? 'default' : 'outline'"
						size="sm"
						:class="{'devlab-refresh-pulse': newActivity }"
						:disabled="busy"
						@click="refresh"
					>
						<RefreshCw class="size-3.5" aria-hidden="true" />
						{{ t(newActivity ? "New activity · Refresh" : "Refresh") }}
					</Button>
					<Button
						v-if="kind === 'sms' && canDelete"
						variant="outline"
						size="sm"
						data-inbox-simulate-inbound
						@click="simulateInboundOpen = true"
					>
						<Plus class="size-3.5" aria-hidden="true" />
						{{ t("Simulate incoming SMS") }}
					</Button>
				</div>
			</div>
			<Dialog v-if="kind === 'sms' && canDelete" v-model:open="simulateInboundOpen">
				<DialogContent class="devlab-sim-dialog sm:max-w-xl" :close-label="t('Close')">
					<DialogHeader>
						<DialogTitle>{{ t("Simulate incoming SMS") }}</DialogTitle>
						<DialogDescription>
							{{
								t(
									"Send a simulated incoming message to an approved application receiver. No SMS is sent.",
								)
							}}
						</DialogDescription>
					</DialogHeader>
					<SimulatedInboundSMS
						:key="environment.id"
						embedded
						:environment="environment.id"
						@queued="showSimulatedInbound"
					/>
				</DialogContent>
			</Dialog>
			<Dialog
				v-if="detail && detailKind === 'sms' && canDelete && detail.Direction !== 'inbound' && !detail.Schedule"
				v-model:open="simulateSmsStatusOpen"
			>
				<DialogContent class="devlab-sim-dialog sm:max-w-xl" :close-label="t('Close')">
					<DialogHeader>
						<DialogTitle>{{ t("Simulate SMS status") }}</DialogTitle>
						<DialogDescription>
							{{ t("Queue a delivery status callback for this message. No SMS is sent.") }}
						</DialogDescription>
					</DialogHeader>
					<SimulatedSMSStatus
						:key="`${environment.id}:${detail.ID}:status`"
						embedded
						:environment="environment.id"
						:message-id="detail.ID"
						:initial-account="detail.AccountSID || ''"
						@queued="onSimulationQueued"
					/>
				</DialogContent>
			</Dialog>
			<Dialog v-if="detail && detailKind === 'messages' && canDelete" v-model:open="simulateEmailEventsOpen">
				<DialogContent class="devlab-sim-dialog sm:max-w-xl" :close-label="t('Close')">
					<DialogHeader>
						<DialogTitle>{{ t("Simulate email events") }}</DialogTitle>
						<DialogDescription>
							{{ t("Queue open, click, or bounce events for this message. No email is sent.") }}
						</DialogDescription>
					</DialogHeader>
					<SimulatedEmailEvents
						:key="`${environment.id}:${detail.ID}:events`"
						embedded
						:environment="environment.id"
						:message-id="detail.ID"
						:initial-recipient="detail.To?.[0]?.Address || ''"
						@queued="onSimulationQueued"
					/>
				</DialogContent>
			</Dialog>
			<Dialog v-if="detail && detailKind === 'messages' && canDelete" v-model:open="simulateIncomingEmailOpen">
				<DialogContent class="devlab-sim-dialog sm:max-w-xl" :close-label="t('Close')">
					<DialogHeader>
						<DialogTitle>{{ t("Simulate incoming email") }}</DialogTitle>
						<DialogDescription>
							{{
								t(
									"Send this email's headers, body and attachments to an approved application receiver. No email is sent.",
								)
							}}
						</DialogDescription>
					</DialogHeader>
					<SimulatedIncomingEmail
						:key="`${environment.id}:${detail.ID}:incoming`"
						embedded
						:environment="environment.id"
						:message-id="detail.ID"
						:initial-recipient="detail.To?.[0]?.Address || ''"
						@queued="onSimulationQueued"
					/>
				</DialogContent>
			</Dialog>
			<CaptureFilterChips
				v-if="filterableKind && !tagFilter"
				class="devlab-inbox-filter-chips"
				:query="submittedQuery"
				:channel="kind"
				data-inbox-filter-chips
				@apply="applyFilterQuery"
			/>
			<p v-if="tagFilter" class="devlab-active-tag-filter text-xs text-muted-foreground">
				{{ t("Filtered by tag:") }} <bdi dir="auto">{{ tagFilter }}</bdi>
				<Button type="button" variant="link" size="sm" class="h-auto px-1" @click="clearTagFilter">
					{{ t("Clear filter") }}
				</Button>
			</p>
			<section
				v-if="kind === 'runs'"
				class="devlab-inbox-timeline mb-3"
				data-inbox-timeline
				:data-inbox-timeline-state="timelineActive ? 'active' : 'prompt'"
				:data-inbox-timeline-correlation="timelineActive ? submittedQuery : undefined"
			>
				<p class="text-sm text-muted-foreground mb-2">{{ t("Shared DevLab correlation timeline") }} · {{ t("Test run") }}</p>
				<p class="text-sm text-muted-foreground mb-0">
					{{ t("Find related captures across channels using their shared correlation ID.") }}
					{{ t("Results can change while you browse. Refresh to see new activity.") }}
				</p>
				<p v-if="timelineActive" class="text-sm mb-0 mt-2" data-inbox-timeline-active>
					{{ t("Showing captures for correlation ID") }}
					<code dir="ltr">{{ submittedQuery }}</code>
					{{ t("in this environment only.") }}
				</p>
			</section>
			<p v-if="localCopyNotice" class="text-sm text-muted-foreground" role="status">{{ t(localCopyNotice) }}</p>
			<div
				v-if="copyInterruptedHere"
				class="rounded-md border border-border bg-muted/50 px-3 py-2 text-sm"
				role="status"
			>
				{{
					t(
						"An interrupted copy request may have completed. Check this environment's inbox before trying again; another attempt creates another copy.",
					)
				}}
				<Button type="button" variant="outline" size="sm" class="ms-2" @click="dismissCopyInterruption">
					{{ t("I checked the inbox") }}
				</Button>
			</div>
			<div
				v-if="error"
				ref="errorRegion"
				class="mb-3 flex flex-wrap items-center gap-2 rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm"
				role="alert"
				tabindex="-1"
				data-inbox-list-error
			>
				<span class="min-w-0 flex-1">{{ t(error) }}</span>
				<a
					v-if="rawRecovery"
					:href="path(`/${encodeURIComponent(rawRecovery)}/raw?dl=1`, 'messages')"
					:class="buttonVariants({ variant: 'outline', size: 'sm' })"
					download
					>{{ t("Download .eml") }}</a
				>
				<Button
					v-if="listLoadError"
					type="button"
					variant="destructive"
					size="sm"
					:disabled="busy"
					@click="refresh"
				>
					{{ t("Try again") }}
				</Button>
			</div>
			<div class="devlab-capture-split" :class="{'is-detail-open': detailOpen }" data-inbox-split>
				<div id="project-capture-list" ref="listRegion" class="devlab-capture-list-pane">
					<div
						v-if="busy && !items.length"
						class="devlab-inbox-list-empty space-y-3 p-4"
						data-inbox-list-state="loading"
						aria-busy="true"
						aria-label="Loading captures…"
					>
						<div v-for="n in 6" :key="n" class="space-y-2">
							<Skeleton class="h-3 w-3/4" />
							<Skeleton class="h-3 w-1/2" />
						</div>
					</div>
					<Empty
						v-else-if="!busy && listLoadError && !items.length"
						class="devlab-inbox-list-empty is-error mp-enter border-0 bg-transparent"
						data-inbox-list-state="load-error"
						role="status"
					>
						<EmptyMedia>
							<TriangleAlert class="size-5 text-destructive" aria-hidden="true" />
						</EmptyMedia>
						<EmptyTitle>{{ t("Unable to load captured data.") }}</EmptyTitle>
						<EmptyDescription>
							{{ t("Project and environment context is unchanged. Refresh to try again.") }}
						</EmptyDescription>
						<EmptyContent>
							<Button type="button" variant="outline" size="sm" :disabled="busy" @click="refresh">
								{{ t("Try again") }}
							</Button>
						</EmptyContent>
					</Empty>
					<Empty
						v-else-if="!busy && !error && !items.length"
						class="devlab-inbox-list-empty mp-enter border-0 bg-transparent"
						:data-inbox-list-state="listEmptyState"
						:data-inbox-channel="inboxChannel"
						role="status"
					>
						<EmptyMedia>
							<component :is="listEmptyIcon" class="size-5 text-primary" aria-hidden="true" />
						</EmptyMedia>
						<EmptyTitle>{{ t(listEmptyTitle) }}</EmptyTitle>
						<EmptyDescription v-if="listEmptyHint">{{ t(listEmptyHint) }}</EmptyDescription>
						<EmptyContent v-if="showConnectionGuide">
							<RouterLink
								:to="integrationRoute"
								:class="buttonVariants({ variant: 'outline', size: 'sm' })"
								data-inbox-connection-guide
							>
								{{ t("View connection guide") }}
							</RouterLink>
						</EmptyContent>
					</Empty>
					<div
						v-else
						class="devlab-capture-list mp-stagger divide-y divide-border"
						:data-inbox-timeline-list="kind === 'runs' ? 'results' : undefined"
						role="list"
					>
						<div
							v-for="(item, index) in items"
							:key="`${item._kind || kind}:${item.ID}`"
							class="devlab-capture-card"
							:class="{ active: detail?.ID === item.ID && detailKind === (item._kind || kind) }"
							:style="{ '--mp-i': Math.min(index, 12) }"
							:data-inbox-timeline-item="kind === 'runs' ? 'capture' : undefined"
							:data-timeline-kind="kind === 'runs' ? item._kind : undefined"
							role="listitem"
						>
							<button
								type="button"
								class="devlab-capture-card-body"
								:aria-pressed="detail?.ID === item.ID && detailKind === (item._kind || kind)"
								:aria-current="
									detail?.ID === item.ID && detailKind === (item._kind || kind) ? 'true' : undefined
								"
								aria-controls="project-capture-detail"
								@click="show(item)"
							>
								<div class="devlab-capture-card-main">
									<span v-if="isUnreadCapture(item, kind)" class="sr-only">{{ t("Unread") }}.</span>
									<strong
										class="devlab-capture-title break-words"
										:class="{'is-unread': isUnreadCapture(item, kind) }"
										dir="auto"
										>{{
											(item._kind || kind) === "sms"
												? item.From ||
													t(
														item.MessagingServiceSID
															? "Sender not selected"
															: "Sender not supplied",
													)
												: item.Subject ||
													(item.Method
														? `${item.Method} ${item.Path}`
														: typeof item.From === "object"
															? item.From?.Address
															: item.From || "")
										}}</strong
									>
									<span
										v-if="(item._kind || kind) === 'sms' && item.To"
										class="devlab-capture-recipient"
										>{{ t("To") }}: <bdi dir="ltr">{{ item.To }}</bdi></span
									>
									<span
										v-if="
											(item._kind || kind) === 'messages' &&
											((item.Subject && (item.From?.Name || item.From?.Address)) ||
												emailRecipients(item))
										"
										class="devlab-capture-sender"
										><template v-if="item.Subject && (item.From?.Name || item.From?.Address)"
											><span class="sr-only">{{ t("From") }}: </span
											><bdi dir="auto">{{ item.From.Name || item.From.Address }}</bdi></template
										><template v-if="emailRecipients(item)"
											><span
												v-if="item.Subject && (item.From?.Name || item.From?.Address)"
												class="devlab-capture-arrow"
												aria-hidden="true"
												>→</span
											><span class="sr-only">{{ t("To") }}: </span
											><bdi>{{ emailRecipients(item) }}</bdi></template
										></span
									>
									<span v-if="kind === 'all' || kind === 'runs'" class="devlab-capture-meta">{{
										t(
											item._kind === "messages"
												? "Email"
												: item._kind === "sms"
													? "SMS"
													: "Webhook",
										)
									}}</span>
									<span
										v-if="
											(item._kind || kind) === 'webhooks' &&
											!canDisplayWebhookText(item.Snippet, item.SnippetIsUTF8)
										"
										class="devlab-capture-snippet"
										>{{ t("Preview unavailable") }}</span
									>
									<span v-else class="devlab-capture-snippet break-words" dir="auto">{{
										item.Snippet || item.Body
									}}</span>
								</div>
								<time class="devlab-capture-card-time" :datetime="item.Created">{{
									new Date(item.Created).toLocaleString(
										locale === "ar" ? "ar-SA-u-ca-gregory" : undefined,
									)
								}}</time>
							</button>
						</div>
					</div>
					<div v-if="kind !== 'all'" class="devlab-list-pager">
						<span class="text-xs tabular-nums text-muted-foreground">{{
							total !== null ? t("Results: {count}", { count: total }) : ""
						}}</span>
						<div class="flex items-center gap-0.5">
							<Button
								variant="ghost"
								size="icon-sm"
								:aria-label="t('Previous')"
								:title="t('Previous')"
								:disabled="busy || start === 0"
								@click="page(-50)"
							>
								<ChevronLeft class="size-4 rtl:-scale-x-100" aria-hidden="true" />
							</Button>
							<Button
								variant="ghost"
								size="icon-sm"
								:aria-label="t('Next')"
								:title="t('Next')"
								:disabled="busy || !nextCursor"
								@click="page(50)"
							>
								<ChevronRight class="size-4 rtl:-scale-x-100" aria-hidden="true" />
							</Button>
						</div>
					</div>
					<div v-else-if="total !== null" class="mt-3 px-2 pb-2">
						<p class="text-muted-foreground mb-2 text-xs tabular-nums">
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
							<Button
								v-if="searchPages[category.id]?.next"
								variant="outline"
								size="sm"
								class="mb-2 me-2"
								:disabled="busy"
								@click="loadMore(category.id)"
							>
								{{ t("Load more {category}", { category: category.label }) }}
							</Button>
						</template>
					</div>
				</div>
				<div
					id="project-capture-detail"
					ref="detailRegion"
					class="devlab-capture-reading-pane"
					role="region"
					tabindex="-1"
					:aria-label="t('Selected record details')"
					:data-inbox-detail-state="detail ? 'selected' : items.length ? 'prompt' : undefined"
					:data-inbox-detail-kind="detail ? detailKind : undefined"
					:data-inbox-environment="environment.id"
				>
					<div v-if="detail" class="devlab-reader" :data-reader-kind="detailKind">
						<div
							class="devlab-reader-toolbar mp-glass flex flex-wrap items-center gap-0.5"
							role="toolbar"
							:aria-label="t('Record actions')"
						>
							<SimpleTooltip :content="t('Back to captures')">
								<Button
									type="button"
									variant="ghost"
									size="icon-sm"
									class="-ms-0.5 min-[992px]:hidden"
									aria-controls="project-capture-list"
									:aria-label="t('Back to captures')"
									@click="returnToList"
								>
									<ArrowLeft class="size-4 rtl:-scale-x-100" aria-hidden="true" />
								</Button>
							</SimpleTooltip>
							<span class="devlab-reader-kind inline-flex items-center gap-1.5 text-xs font-medium">
								<Mail v-if="detailKind === 'messages'" class="size-3.5 shrink-0" aria-hidden="true" />
								<MessageSquareText
									v-else-if="detailKind === 'sms'"
									class="size-3.5 shrink-0"
									aria-hidden="true"
								/>
								<ArrowLeftRight v-else class="size-3.5 shrink-0" aria-hidden="true" />
								{{ t(detailKind === "messages" ? "Email" : detailKind === "sms" ? "SMS" : "Webhooks") }}
							</span>
							<span class="flex-1"></span>
							<SimpleTooltip v-if="detailKind !== 'webhooks'" :content="t('Find verification code')">
								<Button
									type="button"
									variant="ghost"
									size="icon-sm"
									:aria-label="t('Find verification code')"
									:disabled="busy"
									@click="findCode"
								>
									<KeyRound class="size-4" aria-hidden="true" />
								</Button>
							</SimpleTooltip>
							<SimpleTooltip v-if="detailKind === 'messages'" :content="t('Open in email client (.eml)')">
								<a
									:href="path(`/${encodeURIComponent(detail.ID)}/raw?dl=1`, 'messages')"
									:class="buttonVariants({ variant: 'ghost', size: 'icon-sm' })"
									data-inbox-open-client-action
									data-inbox-download-eml
									download
								>
									<ExternalLink class="size-4" aria-hidden="true" />
									<span class="sr-only">{{ t("Open in email client (.eml)") }}</span>
								</a>
							</SimpleTooltip>
							<SimpleTooltip
								v-if="canCopy"
								:content="t(copiedCaptureID === detail.ID ? 'Copied' : 'Copy capture ID')"
							>
								<Button
									type="button"
									variant="ghost"
									size="icon-sm"
									data-inbox-copy-id
									:aria-label="t('Copy capture ID')"
									@click="copyCaptureID(detail.ID)"
								>
									<Check
										v-if="copiedCaptureID === detail.ID"
										class="size-4 text-primary"
										aria-hidden="true"
									/>
									<Clipboard v-else class="size-4" aria-hidden="true" />
								</Button>
							</SimpleTooltip>
							<SimpleTooltip v-if="canDelete" :content="t('Delete record')">
								<Button
									type="button"
									variant="ghost"
									size="icon-sm"
									class="text-destructive hover:bg-destructive/10 hover:text-destructive"
									data-inbox-delete="true"
									:aria-label="t('Delete record')"
									:disabled="busy"
									@click="requestRemove"
								>
									<Trash2 class="size-4" aria-hidden="true" />
								</Button>
							</SimpleTooltip>
						</div>

						<div class="devlab-reader-scroll">
							<p
								v-if="timelineActive"
								class="devlab-reader-timeline"
								data-inbox-timeline-detail
								:data-inbox-timeline-correlation="submittedQuery"
							>
								<GitBranch class="size-3.5 shrink-0" aria-hidden="true" />
								{{ t("Shared DevLab correlation timeline") }} ·
								<code dir="ltr">{{ submittedQuery }}</code>
							</p>

							<section
								class="devlab-inbox-channel-surface devlab-reader-surface mp-fade"
								:class="{'devlab-mail-reading': detailKind === 'messages' }"
								:data-inbox-channel-surface="
									detailKind === 'messages' ? 'email' : detailKind === 'sms' ? 'sms' : 'webhooks'
								"
							>
								<!-- Header -->
								<header
									class="devlab-reader-header"
									:data-inbox-reading-header="detailKind === 'messages' ? '' : undefined"
								>
									<template v-if="detailKind === 'messages'">
										<div class="flex items-start gap-3">
											<Avatar class="mt-0.5 size-9">
												<AvatarFallback>{{ senderInitial }}</AvatarFallback>
											</Avatar>
											<div class="min-w-0 flex-1">
												<div
													class="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1"
												>
													<h3 class="devlab-reader-subject" dir="auto">
														{{ detail.Subject || t("(No subject)") }}
													</h3>
													<time
														class="shrink-0 text-xs tabular-nums text-muted-foreground"
														:datetime="detail.Created || detail.Date"
														>{{ formatDateTime(detail.Created || detail.Date) }}</time
													>
												</div>
												<ScopedEmailMetadata :message="detail" compact />
											</div>
										</div>
										<div v-if="(detail.Tags || []).length" class="mt-3 flex flex-wrap gap-1.5">
											<Badge
												v-for="tag in detail.Tags"
												:key="tag"
												variant="outline"
												class="font-normal"
												dir="auto"
												>{{ tag }}</Badge
											>
										</div>
									</template>
									<template v-else-if="detailKind === 'sms'">
										<div class="flex items-start gap-3">
											<Avatar class="mt-0.5 size-9">
												<AvatarFallback>
													<Smartphone class="size-4" aria-hidden="true" />
												</AvatarFallback>
											</Avatar>
											<div class="min-w-0 flex-1">
												<div
													class="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1"
												>
													<h3 class="devlab-reader-subject devlab-sms-parties">
														<bdi v-if="detail.From" dir="ltr">{{ detail.From }}</bdi>
														<span v-else>{{
															t(
																detail.MessagingServiceSID
																	? "Sender not selected"
																	: "Sender not supplied",
															)
														}}</span>
														<ArrowRight
															class="mx-1.5 inline size-3.5 text-muted-foreground rtl:-scale-x-100"
															aria-hidden="true"
														/>
														<span class="sr-only">{{ t("To") }}</span>
														<bdi dir="ltr">{{ detail.To }}</bdi>
													</h3>
													<time
														class="shrink-0 text-xs tabular-nums text-muted-foreground"
														:datetime="detail.Created"
														>{{ formatDateTime(detail.Created) }}</time
													>
												</div>
												<p
													class="mb-0 mt-1 flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground"
												>
													<Badge variant="outline" class="font-normal">{{
														t(
															detail.Direction === "inbound"
																? "Simulated incoming SMS"
																: "SMS",
														)
													}}</Badge>
													<span v-if="detail.MessagingServiceSID">
														{{ t("Sender service ID") }}:
														<bdi dir="ltr" translate="no" class="font-mono">{{
															detail.MessagingServiceSID
														}}</bdi>
													</span>
												</p>
											</div>
										</div>
									</template>
									<template v-else>
										<div class="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1">
											<h3
												class="devlab-reader-subject flex min-w-0 items-baseline gap-2"
												dir="ltr"
											>
												<span class="devlab-reader-method">{{ detail.Method }}</span>
												<bdi class="min-w-0 break-all font-mono text-sm font-medium">{{
													detail.Path
												}}</bdi>
											</h3>
											<time
												class="shrink-0 text-xs tabular-nums text-muted-foreground"
												:datetime="detail.Created"
												>{{ formatDateTime(detail.Created) }}</time
											>
										</div>
									</template>
									<div v-if="code || codeError" class="devlab-reader-code" role="status">
										<template v-if="code">
											<KeyRound class="size-3.5 text-primary" aria-hidden="true" />
											<span class="text-xs text-muted-foreground">{{
												t("Verification code:")
											}}</span>
											<code dir="ltr" translate="no">{{ code }}</code>
											<Button
												v-if="canCopy"
												type="button"
												variant="ghost"
												size="icon-sm"
												:aria-label="t('Copy')"
												@click="copyCaptureID(code)"
											>
												<Check
													v-if="copiedCaptureID === code"
													class="size-4 text-primary"
													aria-hidden="true"
												/>
												<Clipboard v-else class="size-4" aria-hidden="true" />
											</Button>
										</template>
										<span v-else class="text-xs text-muted-foreground">{{ t(codeError) }}</span>
									</div>
								</header>

								<!-- Tabs -->
								<Tabs
									:model-value="readerTab"
									class="devlab-reader-tabs gap-0"
									:data-inbox-inspection="detailKind === 'messages' ? '' : undefined"
									@update:model-value="selectReaderTab"
								>
									<TabsList
										variant="line"
										class="devlab-reader-tablist"
										:aria-label="t(detailKind === 'messages' ? 'Email view' : 'Record sections')"
										:data-inbox-email-views="detailKind === 'messages' ? '' : undefined"
									>
										<TabsTrigger v-for="tab in readerTabs" :key="tab.id" :value="tab.id">
											{{ t(tab.label) }}
											<span v-if="tab.count" class="devlab-reader-count">{{ tab.count }}</span>
										</TabsTrigger>
									</TabsList>

									<!-- Email body views -->
									<template v-if="detailKind === 'messages'">
										<TabsContent
											v-for="view in emailBodyViews"
											:key="view"
											:value="view"
											class="devlab-reader-panel devlab-reader-panel--body"
											data-inbox-email-reader
										>
											<ScopedEmailBody
												:key="`${detail.ID}:${view}`"
												:view="view"
												:html="detail.HTML"
												:text="detail.Text"
												:text-generated="detail.TextIsGenerated === true"
												:amp-source="detail.AMPSource || ''"
												:amp-unavailable="detail.AMPSourceUnavailable === true"
												:parts="emailParts"
												:part-prefix="
													path(`/${encodeURIComponent(detail.ID)}/part/`, 'messages')
												"
											/>
										</TabsContent>
										<TabsContent value="headers" class="devlab-reader-panel">
											<p
												v-if="inspectionLoading && inspectionType === 'headers' && !inspection"
												class="devlab-reader-muted"
												role="status"
											>
												{{ t("Loading headers…") }}
											</p>
											<ScopedEmailInspection
												v-if="inspection && inspectionType === 'headers'"
												:key="`${detail.ID}:headers`"
												type="headers"
												:result="inspection"
											/>
											<div v-if="inspectionError" class="devlab-reader-error" role="status">
												<span>{{ t(inspectionError) }}</span>
												<Button
													type="button"
													variant="outline"
													size="sm"
													@click="inspect(inspectionType)"
												>
													{{ t("Try again") }}
												</Button>
											</div>
										</TabsContent>
										<TabsContent value="checks" class="devlab-reader-panel">
											<div class="flex flex-wrap items-center gap-2">
												<span class="text-xs font-medium text-muted-foreground">{{
													t("Inspect")
												}}</span>
												<div
													class="devlab-segmented"
													role="group"
													:aria-label="t('Inspect')"
													data-inbox-email-inspect
												>
													<button
														v-for="tool in [
															{ id: 'links', label: 'Web addresses' },
															...(detail.HTML
																? [
																		{
																			id: 'image-alternatives',
																			label: 'Image text alternatives',
																		},
																	]
																: []),
															...(detail.HTML
																? [{ id: 'html-check', label: 'HTML check' }]
																: []),
														]"
														:key="tool.id"
														type="button"
														:aria-pressed="inspectionType === tool.id"
														:disabled="busy"
														@click="inspect(tool.id)"
													>
														{{ t(tool.label) }}
													</button>
												</div>
											</div>
											<p
												v-if="inspectionLoading && !inspection && !inspectionError"
												class="devlab-reader-muted"
												role="status"
											>
												{{
													t(
														inspectionType === "links"
															? "Loading addresses…"
															: inspectionType === "image-alternatives"
																? "Checking image alternatives…"
																: "Checking HTML…",
													)
												}}
											</p>
											<ScopedEmailInspection
												v-if="inspection && checkOperations.includes(inspectionType)"
												:key="`${detail.ID}:${inspectionType}`"
												:type="inspectionType"
												:result="inspection"
											/>
											<div v-if="inspectionError" class="devlab-reader-error" role="status">
												<span>{{ t(inspectionError) }}</span>
												<Button
													type="button"
													variant="outline"
													size="sm"
													@click="inspect(inspectionType)"
												>
													{{ t("Try again") }}
												</Button>
											</div>
										</TabsContent>
										<TabsContent v-if="emailParts.length" value="files" class="devlab-reader-panel">
											<section
												v-for="group in emailFiles"
												:key="group.label"
												class="devlab-email-files"
											>
												<h4 class="devlab-reader-section-title">
													{{ t(group.label) }}
													<span class="text-muted-foreground tabular-nums"
														>({{ group.parts.length }})</span
													>
												</h4>
												<ul class="devlab-file-list">
													<li v-for="attachment in group.parts" :key="attachment.PartID">
														<Paperclip
															class="size-3.5 text-muted-foreground"
															aria-hidden="true"
														/>
														<a
															class="min-w-0 flex-1 truncate"
															:href="
																path(
																	`/${encodeURIComponent(detail.ID)}/part/${encodeURIComponent(attachment.PartID)}`,
																	'messages',
																)
															"
															><bdi dir="auto">{{
																attachment.FileName ||
																attachment.ContentID ||
																t("Attachment")
															}}</bdi></a
														>
														<span
															class="shrink-0 text-xs tabular-nums text-muted-foreground"
															>{{ getFileSize(attachment.Size) }}</span
														>
													</li>
												</ul>
											</section>
										</TabsContent>
									</template>

									<!-- SMS message -->
									<TabsContent
										v-if="detailKind === 'sms'"
										value="message"
										class="devlab-reader-panel"
									>
										<div class="devlab-sms-thread">
											<p
												class="devlab-sms-bubble devlab-sms-body"
												:class="{'is-outbound': detail.Direction !== 'inbound' }"
												dir="auto"
											>
												{{ detail.Body || t("(No body)") }}
											</p>
											<span
												class="devlab-sms-meta tabular-nums"
												:class="{'is-outbound': detail.Direction !== 'inbound' }"
											>
												{{ t("{count} characters", { count: smsBodyLength }) }}
												<template v-if="detail.ForcedMMS">
													· {{ t("Requested as MMS") }}</template
												>
											</span>
										</div>
										<SMSFeedback :feedback="detail.Feedback || ''" />
										<p v-if="smsMediaRefreshFailed" class="devlab-reader-muted" role="status">
											{{ t("Media links could not be refreshed.") }}
											<Button
												type="button"
												variant="link"
												size="sm"
												class="h-auto px-1"
												@click="smsMediaRefresh.request()"
											>
												{{ t("Try again") }}
											</Button>
										</p>
										<SMSMediaLinks
											:urls="detail.MediaURLs || []"
											:declared-types="detail.DeclaredMediaContentTypes || []"
										/>
									</TabsContent>

									<!-- Webhook request -->
									<template v-if="detailKind === 'webhooks'">
										<TabsContent value="request" class="devlab-reader-panel">
											<ScopedWebhookDetail
												:message="detail"
												:body-url="path(`/${encodeURIComponent(detail.ID)}/body`, 'webhooks')"
												:assertion-url="
													path(`/${encodeURIComponent(detail.ID)}/assert-json`, 'webhooks')
												"
												:schema-assertion-url="
													path(`/${encodeURIComponent(detail.ID)}/assert-schema`, 'webhooks')
												"
												:hmac-assertion-url="
													path(`/${encodeURIComponent(detail.ID)}/assert-hmac`, 'webhooks')
												"
												:header-assertion-url="
													path(`/${encodeURIComponent(detail.ID)}/assert-header`, 'webhooks')
												"
											/>
										</TabsContent>
										<TabsContent v-if="canDelete" value="replay" class="devlab-reader-panel">
											<ScopedWebhookReplay
												:key="`${environment.id}-${detail.ID}`"
												class="devlab-reader-section"
												embedded
												:url="path(`/${encodeURIComponent(detail.ID)}/replay`, 'webhooks')"
											/>
										</TabsContent>
									</template>

									<!-- Activity (email) / Delivery (SMS) -->
									<TabsContent
										v-if="detailKind !== 'webhooks'"
										:value="detailKind === 'sms' ? 'delivery' : 'activity'"
										class="devlab-reader-panel"
										data-inbox-secondary-tools
									>
										<section v-if="detailKind === 'sms'" class="devlab-reader-section">
											<h4 class="devlab-reader-section-title">{{ t("Delivery status") }}</h4>
											<SMSScheduleStatus :schedule="detail.Schedule || null" />
											<SMSQueueStatus :queue="detail.Queue || null" detailed />
											<p v-if="!detail.Schedule && !detail.Queue" class="devlab-reader-muted">
												{{ t("No queue or schedule is attached to this message.") }}
											</p>
										</section>
										<section class="devlab-reader-section">
											<div class="flex flex-wrap items-center justify-between gap-2">
												<div>
													<h4 class="devlab-reader-section-title">
														{{ t("Delivery scenario") }}
													</h4>
													<p class="devlab-reader-muted">
														{{
															t(
																"Preview only; displaying this sequence does not send a callback.",
															)
														}}
													</p>
												</div>
												<Button variant="outline" size="sm" :disabled="busy" @click="simulate">
													<Signpost class="size-4" aria-hidden="true" />
													{{ t("Show delivery scenario") }}
												</Button>
											</div>
											<ol v-if="simulation" class="devlab-timeline" role="status">
												<li
													v-for="(step, index) in simulation"
													:key="index"
													:class="{'is-error': step.error_code }"
												>
													<span class="devlab-timeline-dot" aria-hidden="true"></span>
													<span class="font-medium" dir="ltr">{{ step.status }}</span>
													<span v-if="step.error_code" class="text-xs text-muted-foreground">
														· {{ step.error_code }} {{ step.error_message }}</span
													>
												</li>
											</ol>
											<p v-if="simulationError" class="devlab-reader-error" role="status">
												{{ t(simulationError) }}
											</p>
										</section>
										<section
											v-if="
												detailKind === 'sms' &&
												canDelete &&
												detail.Direction !== 'inbound' &&
												!detail.Schedule
											"
											class="devlab-reader-section"
										>
											<div class="flex flex-wrap items-center justify-between gap-2">
												<div>
													<h4 class="devlab-reader-section-title">
														{{ t("Simulate SMS status") }}
													</h4>
													<p class="devlab-reader-muted">
														{{
															t(
																"Queue a delivery status callback for this message. No SMS is sent.",
															)
														}}
													</p>
												</div>
												<Button
													variant="outline"
													size="sm"
													@click="simulateSmsStatusOpen = true"
												>
													<Radio class="size-4" aria-hidden="true" />
													{{ t("Open simulation") }}
												</Button>
											</div>
										</section>
										<template v-if="detailKind === 'messages' && canDelete">
											<section class="devlab-reader-section">
												<div class="flex flex-wrap items-center justify-between gap-2">
													<div>
														<h4 class="devlab-reader-section-title">
															{{ t("Simulate email events") }}
														</h4>
														<p class="devlab-reader-muted">
															{{
																t(
																	"Queue open, click, or bounce events for this message. No email is sent.",
																)
															}}
														</p>
													</div>
													<Button
														variant="outline"
														size="sm"
														@click="simulateEmailEventsOpen = true"
													>
														<Activity class="size-4" aria-hidden="true" />
														{{ t("Open simulation") }}
													</Button>
												</div>
											</section>
											<section class="devlab-reader-section">
												<div class="flex flex-wrap items-center justify-between gap-2">
													<div>
														<h4 class="devlab-reader-section-title">
															{{ t("Simulate incoming email") }}
														</h4>
														<p class="devlab-reader-muted">
															{{
																t(
																	"Send this email's headers, body and attachments to an approved application receiver. No email is sent.",
																)
															}}
														</p>
													</div>
													<Button
														variant="outline"
														size="sm"
														@click="simulateIncomingEmailOpen = true"
													>
														<Send class="size-4" aria-hidden="true" />
														{{ t("Open simulation") }}
													</Button>
												</div>
											</section>
										</template>
										<ScopedCallbackReport
											:key="`${detailKind}-${detail.ID}-${callbackVersion}`"
											class="devlab-reader-section"
											:kind="detailKind === 'messages' ? 'email' : 'sms'"
											:url="path(`/${encodeURIComponent(detail.ID)}/callback`, detailKind)"
										/>
									</TabsContent>

									<!-- Details -->
									<TabsContent
										v-if="detailKind !== 'webhooks'"
										value="details"
										class="devlab-reader-panel"
										data-inbox-message-details
									>
										<section class="devlab-reader-section">
											<h4 class="devlab-reader-section-title">{{ t("Message details") }}</h4>
											<dl class="devlab-reader-dl">
												<div data-inbox-capture-id>
													<dt>{{ t("Message ID") }}</dt>
													<dd class="flex items-center gap-1">
														<code dir="ltr" translate="no" class="break-all">{{
															detail.ID
														}}</code>
														<Button
															v-if="canCopy"
															type="button"
															variant="ghost"
															size="icon-sm"
															:aria-label="t('Copy capture ID')"
															@click="copyCaptureID(detail.ID)"
														>
															<Check
																v-if="copiedCaptureID === detail.ID"
																class="size-4 text-primary"
																aria-hidden="true"
															/>
															<Clipboard v-else class="size-4" aria-hidden="true" />
														</Button>
													</dd>
												</div>
												<template v-if="detailKind === 'sms'">
													<div v-if="detail.MessagingServiceSID">
														<dt>{{ t("Sender service ID") }}</dt>
														<dd>
															<code dir="ltr" translate="no">{{
																detail.MessagingServiceSID
															}}</code>
														</dd>
													</div>
													<div v-if="detail.AccountSID">
														<dt>{{ t("Account ID") }}</dt>
														<dd>
															<code dir="ltr" translate="no">{{
																detail.AccountSID
															}}</code>
														</dd>
													</div>
													<div v-if="detail.ForcedMMS">
														<dt>{{ t("Requested as MMS") }}</dt>
														<dd>{{ t("Yes") }}</dd>
													</div>
												</template>
												<div v-if="detailKind === 'messages' && detail.EmailStream">
													<dt>{{ t("Email stream") }}</dt>
													<dd>
														<code dir="ltr" translate="no">{{ detail.EmailStream }}</code>
													</dd>
												</div>
											</dl>
										</section>
										<template v-if="detailKind === 'messages'">
											<section class="devlab-reader-section">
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
											</section>
											<EmailCaptureMetadata
												:metadata="detail.CaptureMetadata"
												:unavailable="detail.CaptureMetadataUnavailable"
											/>
											<EmailUnsubscribe :message="detail" />
											<EmailTrackingSettings
												:tracking="detail.Tracking"
												:unavailable="detail.TrackingUnavailable"
											/>
											<EmailDeliverySecurity
												:settings="detail.DeliverySecurity"
												:unavailable="detail.DeliverySecurityUnavailable"
											/>
											<section class="devlab-reader-section">
												<h4 class="devlab-reader-section-title">
													{{ t("Open email in a client") }}
												</h4>
												<details class="devlab-reader-guide" data-inbox-open-client-guide>
													<summary>
														{{ t("How to open this email in Outlook or another client") }}
														<ChevronDown class="size-3.5" aria-hidden="true" />
													</summary>
													<ul>
														<li>
															{{ t("Download the .eml file with Open in email client.") }}
														</li>
														<li>
															{{
																t(
																	"Windows Outlook (classic): double-click the file, or choose Open with Outlook.",
																)
															}}
														</li>
														<li>
															{{
																t(
																	"New Outlook or Outlook on the web: drag the .eml onto the reading pane.",
																)
															}}
														</li>
														<li>
															{{
																t(
																	"Apple Mail or Thunderbird: open or drag the .eml file.",
																)
															}}
														</li>
														<li>
															{{
																t(
																	"Gmail cannot open a local .eml directly; attach the file to a draft to yourself.",
																)
															}}
														</li>
													</ul>
												</details>
											</section>
											<LocalEmailCopy
												v-if="canDelete"
												:key="`${environment.id}:${detail.ID}:copy`"
												class="devlab-reader-section"
												embedded
												:environment="environment.id"
												:message-id="detail.ID"
												@created="showLocalCopy"
												@interrupted="markCopyInterrupted"
											/>
										</template>
										<section
											v-if="detailKind === 'sms' && canDelete && detail.Body"
											class="devlab-reader-section devlab-reader-danger"
										>
											<div class="flex flex-wrap items-center justify-between gap-2">
												<div>
													<h4 class="devlab-reader-section-title">
														{{ t("Clear message body") }}
													</h4>
													<p class="devlab-reader-muted">
														{{
															t(
																"Clear this message body? The record will remain. Previously saved copies are not changed.",
															)
														}}
													</p>
												</div>
												<Button
													type="button"
													variant="outline"
													size="sm"
													class="border-destructive/40 text-destructive hover:bg-destructive/10"
													:disabled="busy"
													@click="clearSMSBody"
												>
													{{ t("Clear message body") }}
												</Button>
											</div>
										</section>
										<p
											v-if="detailKind === 'sms' && bodyNotice"
											ref="bodyNoticeRegion"
											class="devlab-reader-muted"
											role="status"
											tabindex="-1"
										>
											{{ t(bodyNotice) }}
										</p>
									</TabsContent>

									<!-- AI -->
									<TabsContent value="ai" class="devlab-reader-panel">
										<section v-if="aiEnabled" class="devlab-reader-section">
											<div class="flex items-center gap-2">
												<span class="devlab-reader-ai-mark" aria-hidden="true">
													<Sparkles class="size-4" aria-hidden="true" />
												</span>
												<h4 class="devlab-reader-section-title">{{ t("AI assistance") }}</h4>
											</div>
											<div class="grid gap-3 sm:grid-cols-2">
												<div class="grid gap-1.5">
													<Label class="text-xs" for="ai-provider">{{
														t("AI provider")
													}}</Label>
													<select
														id="ai-provider"
														v-model="selectedProvider"
														name="ai-provider"
														:class="selectClass"
														:disabled="busy"
														@change="changeAIProvider"
													>
														<option disabled value="">
															{{ t("Select an approved provider") }}
														</option>
														<option
															v-for="provider in aiProviders"
															:key="provider.id"
															:value="provider.id"
															dir="auto"
														>
															{{ provider.name }} ({{ provider.type }})
														</option>
													</select>
												</div>
												<div class="grid gap-1.5">
													<Label class="text-xs" for="ai-model">{{ t("AI model") }}</Label>
													<select
														id="ai-model"
														v-model="selectedModel"
														name="ai-model"
														:class="selectClass"
														:disabled="busy || !aiProvider"
														@change="resetAIResult"
													>
														<option disabled value="">
															{{ t("Select an approved model") }}
														</option>
														<option
															v-for="model in aiProvider?.models || []"
															:key="model.id"
															:value="model.id"
															dir="auto"
														>
															{{ model.name }}
														</option>
													</select>
												</div>
											</div>
											<div class="devlab-reader-disclosure" role="note">
												<ShieldCheck class="size-4 shrink-0 text-primary" aria-hidden="true" />
												<div class="grid gap-1">
													<p class="mb-0">
														<span v-if="aiProvider"
															>{{ t("Destination") }}:
															<bdi dir="ltr">{{ aiProvider.destination }}</bdi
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
														{{
															t(
																"The provider may keep processing data already sent, even if you cancel.",
															)
														}}
													</p>
													<p class="mb-0 font-medium text-foreground">
														{{
															t(
																"Selected content may contain sensitive information. Send it only if you are allowed to share it with this provider.",
															)
														}}
													</p>
													<p class="mb-0">
														{{
															t(
																"Long captures are limited to the first 16 KiB of selected content.",
															)
														}}
													</p>
												</div>
											</div>
											<div ref="aiActions" class="flex flex-wrap gap-2">
												<Button
													size="sm"
													:disabled="busy || !selectedProvider || !selectedModel"
													@click="requestAI('summary')"
												>
													<Sparkles class="size-4" aria-hidden="true" />
													{{ t("Summarize with AI") }}
												</Button>
												<Button
													variant="outline"
													size="sm"
													:disabled="busy || !selectedProvider || !selectedModel"
													@click="requestAI('test-ideas')"
												>
													{{ t("Suggest test ideas") }}
												</Button>
												<Button
													v-if="aiPending"
													type="button"
													variant="ghost"
													size="sm"
													@click="cancelAIRequest"
												>
													{{ t("Cancel AI request") }}
												</Button>
											</div>
											<p class="devlab-reader-muted" role="status">
												{{
													aiPending
														? t("Contacting the selected AI service…")
														: aiNotice
															? t(aiNotice)
															: ""
												}}
											</p>
											<div v-if="aiResult" class="devlab-reader-ai-result" role="status">
												<strong class="text-sm">{{
													t(
														aiResultType === "summary"
															? "AI summary"
															: "Test ideas — review before use",
													)
												}}</strong>
												<p
													v-if="aiInputTruncated"
													class="mb-0 text-xs text-muted-foreground"
												>
													{{
														t(
															"Only part of this capture was sent to the AI. The result may miss details.",
														)
													}}
												</p>
												<p class="mb-0 whitespace-pre-wrap break-words text-sm" dir="auto">
													{{ aiResult }}
												</p>
											</div>
											<p v-if="aiError" class="devlab-reader-error" role="status">
												{{ t(aiError) }}
											</p>
										</section>
										<p
											v-else-if="aiState === 'loading'"
											class="devlab-reader-muted"
											role="status"
										>
											{{ t("Loading…") }}
										</p>
										<div v-else class="devlab-reader-empty">
											<span class="devlab-reader-ai-mark" aria-hidden="true">
												<Sparkles class="size-4" aria-hidden="true" />
											</span>
											<strong class="text-sm">{{ t("AI assistance") }}</strong>
											<p class="devlab-reader-muted" role="status">
												{{
													t(
														aiState === "error"
															? "Unable to load AI options. Try again."
															: "No AI provider is configured. Ask an administrator to add one.",
													)
												}}
											</p>
											<Button
												v-if="aiState === 'error'"
												type="button"
												variant="outline"
												size="sm"
												@click="loadAIProviders"
											>
												{{ t("Try again") }}
											</Button>
											<RouterLink
												v-else-if="canManageAi"
												to="/settings/ai"
												:class="buttonVariants({ variant: 'outline', size: 'sm' })"
												>{{ t("Configure AI providers") }}</RouterLink
											>
										</div>
									</TabsContent>
								</Tabs>
							</section>
						</div>
						<ConfirmDialog
							v-model:open="deleteConfirmOpen"
							:title="t('Delete record')"
							:description="t('Delete this captured record?')"
							:confirm-label="t('Delete record')"
							@confirm="remove"
						/>
					</div>
					<Empty
						v-else-if="items.length"
						class="devlab-record-empty mp-enter border-0 bg-transparent"
						data-inbox-detail-state="prompt"
						role="status"
					>
						<EmptyMedia>
							<Inbox class="size-5 text-muted-foreground" aria-hidden="true" />
						</EmptyMedia>
						<EmptyTitle>{{ t("Select a message to read it.") }}</EmptyTitle>
						<EmptyDescription>
							{{ t("Choose a message from the list to open it in the reading pane.") }}
						</EmptyDescription>
					</Empty>
				</div>
			</div>
		</div>
	</section>
</template>
