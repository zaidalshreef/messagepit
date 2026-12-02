<script setup>
import { computed, nextTick, onBeforeUnmount, ref, watch } from "vue";
import axios from "axios";
import { ChevronDown, Send } from "lucide-vue-next";
import { useCommon } from "../composables/useCommon";
import { t } from "../stores/locale";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";

const props = defineProps({
	environment: { type: String, required: true },
	kind: {
		type: String,
		required: true,
		validator: (value) =>
			["webhook-replay", "incoming-email", "incoming-sms", "sms-status", "email-event"].includes(value),
	},
});
const settings = {
	"webhook-replay": {
		endpoint: "webhook-replay-settings",
		title: "Replay receivers",
		description: "Replays can send captured request bodies and selected headers.",
	},
	"incoming-email": {
		endpoint: "incoming-email-receiver-settings",
		title: "Incoming email receivers",
		description: "Incoming email simulations send the selected email, including headers and attachments.",
	},
	"incoming-sms": {
		endpoint: "incoming-sms-receiver-settings",
		title: "Incoming SMS receivers",
		description: "Incoming SMS simulations send the message body and phone numbers.",
	},
	"sms-status": {
		endpoint: "sms-status-receiver-settings",
		title: "SMS status receivers",
		description: "Status callbacks send message IDs and phone numbers, but not the message body.",
	},
	"email-event": {
		endpoint: "email-event-receiver-settings",
		title: "Email event receivers",
		description:
			"Approved receivers get events for supported captures, including recipient addresses and event details, but not email bodies or attachments.",
	},
};
const inputPrefix = computed(() => `receiver-${props.kind}`);
const { resolve } = useCommon();
const mode = ref("");
const revision = ref("");
const targets = ref([]);
const loading = ref(false);
const saving = ref(false);
const conflict = ref(false);
const reloadRequired = ref(false);
const error = ref("");
const notice = ref("");
const url = ref("");
const ranges = ref("127.0.0.1/32, ::1/128");
const editing = ref(null);
let controller = null;

function endpoint() {
	return resolve(`/api/v1/environments/${encodeURIComponent(props.environment)}/${settings[props.kind].endpoint}`);
}

function resetForm() {
	url.value = "";
	ranges.value = "127.0.0.1/32, ::1/128";
	editing.value = null;
}

function validateResponse(data) {
	return (
		data &&
		(data.mode === "external" ||
			(data.mode === "managed" &&
				typeof data.revision === "string" &&
				Array.isArray(data.targets) &&
				data.targets.every(
					(item) =>
						typeof item.url === "string" &&
						Array.isArray(item.allowed_ips) &&
						item.allowed_ips.every((range) => typeof range === "string"),
				)))
	);
}

async function load() {
	controller?.abort();
	const current = new AbortController();
	controller = current;
	loading.value = true;
	saving.value = false;
	mode.value = "";
	error.value = "";
	notice.value = "";
	conflict.value = false;
	reloadRequired.value = false;
	resetForm();
	try {
		const { data } = await axios.get(endpoint(), { signal: current.signal });
		if (!validateResponse(data)) throw new Error("invalid response");
		if (current.signal.aborted) return;
		mode.value = data.mode;
		revision.value = data.revision || "";
		targets.value = data.targets || [];
	} catch {
		if (!current.signal.aborted) error.value = "Unable to load receiver settings. Try again.";
	} finally {
		if (controller === current) {
			controller = null;
			loading.value = false;
		}
	}
}

async function save(next) {
	if (saving.value || loading.value || reloadRequired.value) return;
	const current = new AbortController();
	controller = current;
	saving.value = true;
	error.value = "";
	notice.value = "";
	conflict.value = false;
	try {
		const { data } = await axios.put(
			endpoint(),
			{ revision: revision.value, targets: next },
			{ signal: current.signal },
		);
		if (!validateResponse(data) || data.mode !== "managed") throw new Error("invalid response");
		if (current.signal.aborted) return;
		revision.value = data.revision;
		targets.value = data.targets;
		resetForm();
		notice.value = "Receiver settings saved. The receiver has not been contacted.";
	} catch (failure) {
		if (!current.signal.aborted) {
			conflict.value = failure.response?.status === 409;
			reloadRequired.value = failure.response?.status !== 400;
			error.value = conflict.value
				? "Receiver settings changed elsewhere. Reload before trying again."
				: failure.response?.status === 400
					? "Check the receiver URL and IP ranges, then try again."
					: "Unable to save receiver settings. Reload before trying again.";
		}
	} finally {
		if (controller === current) {
			controller = null;
			saving.value = false;
		}
	}
}

function submit() {
	const receiver = {
		url: url.value.trim(),
		allowed_ips: ranges.value
			.split(/[,\n]/)
			.map((value) => value.trim())
			.filter(Boolean),
	};
	const next = targets.value.map((item) => ({ url: item.url, allowed_ips: [...item.allowed_ips] }));
	if (editing.value === null) next.push(receiver);
	else next[editing.value] = receiver;
	save(next);
}

async function edit(index) {
	editing.value = index;
	url.value = targets.value[index].url;
	ranges.value = targets.value[index].allowed_ips.join(", ");
	error.value = "";
	notice.value = "";
	await nextTick();
	document.getElementById(`${inputPrefix.value}-url`)?.focus();
}

function remove(index) {
	if (!window.confirm(t("Remove this receiver? New requests to it will be blocked."))) return;
	save(targets.value.filter((_, itemIndex) => itemIndex !== index));
}

watch(() => [props.environment, props.kind], load, { immediate: true });
onBeforeUnmount(() => controller?.abort());
</script>

<template>
	<details class="group mt-3 rounded-lg border border-border bg-card">
		<summary
			class="flex cursor-pointer list-none items-center justify-between gap-2 rounded-lg px-4 py-3 text-sm font-medium outline-none transition-[box-shadow] duration-150 ease-out focus-visible:ring-2 focus-visible:ring-ring motion-reduce:transition-none [&::-webkit-details-marker]:hidden"
		>
			{{ t(settings[kind].title) }}
			<ChevronDown
				class="size-4 shrink-0 text-muted-foreground transition-transform duration-200 group-open:rotate-180 motion-reduce:transition-none"
				aria-hidden="true"
			/>
		</summary>
		<div class="grid gap-3 border-t border-border px-4 py-3">
			<div class="grid gap-1.5">
				<p class="text-sm text-muted-foreground">
					{{
						t(
							"Approve the exact receiver URL and its IP ranges for this environment. Saving does not contact it.",
						)
					}}
				</p>
				<p class="text-sm text-muted-foreground">{{ t(settings[kind].description) }}</p>
			</div>
			<p v-if="loading" class="text-sm text-muted-foreground" role="status">
				{{ t("Loading receiver settings…") }}
			</p>
			<div
				v-if="error"
				class="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm"
				role="alert"
			>
				<div class="flex flex-wrap items-center gap-2">
					<span>{{ t(error) }}</span>
					<Button v-if="reloadRequired || !mode" type="button" size="sm" variant="outline" @click="load">
						{{ t("Reload saved settings") }}
					</Button>
				</div>
				<span v-if="reloadRequired" class="mt-2 block text-xs">{{
					t("Reloading discards your unsaved changes.")
				}}</span>
			</div>
			<p v-if="notice" class="rounded-md border border-border bg-muted/50 px-3 py-2 text-sm" role="status">
				{{ t(notice) }}
			</p>
			<p
				v-if="mode === 'external'"
				class="rounded-md border border-border bg-muted/50 px-3 py-2 text-sm text-muted-foreground"
			>
				{{ t("These receivers are managed in server configuration.") }}
			</p>
			<template v-else-if="mode === 'managed'">
				<div
					v-if="!targets.length"
					class="flex items-center gap-3 rounded-lg border border-dashed border-border px-4 py-6"
				>
					<span class="grid size-10 shrink-0 place-items-center rounded-lg bg-primary/10 text-primary">
						<Send class="size-5" aria-hidden="true" />
					</span>
					<p class="text-sm text-muted-foreground">{{ t("No receivers approved yet.") }}</p>
				</div>
				<ul v-else class="divide-y divide-border rounded-lg border border-border">
					<li
						v-for="(target, index) in targets"
						:key="target.url"
						class="flex flex-wrap items-center gap-3 px-3 py-2.5 text-sm hover:bg-muted/50"
					>
						<div class="min-w-0 flex-1 break-words">
							<bdi class="font-mono text-xs" dir="ltr" translate="no">{{ target.url }}</bdi
							><br /><span class="text-muted-foreground"
								><bdi class="font-mono text-xs" dir="ltr" translate="no">{{
									target.allowed_ips.join(", ")
								}}</bdi></span
							>
						</div>
						<div class="flex items-center gap-2">
							<Button
								type="button"
								variant="outline"
								size="sm"
								:disabled="saving || reloadRequired || editing !== null"
								:aria-label="t('Edit receiver {url}', { url: target.url })"
								@click="edit(index)"
							>
								{{ t("Edit") }}
							</Button>
							<Button
								type="button"
								variant="ghost"
								size="sm"
								class="text-destructive hover:text-destructive"
								:disabled="saving || reloadRequired || editing !== null"
								:aria-label="t('Remove receiver {url}', { url: target.url })"
								@click="remove(index)"
							>
								{{ t("Remove") }}
							</Button>
						</div>
					</li>
				</ul>
				<form
					v-if="editing !== null || targets.length < 100"
					class="grid gap-4 rounded-lg border border-border bg-muted/30 p-4 sm:grid-cols-2"
					@submit.prevent="submit"
				>
					<h5 class="text-sm font-semibold tracking-tight sm:col-span-2">
						{{ t(editing === null ? "Add receiver" : "Edit receiver") }}
					</h5>
					<div class="grid gap-1.5">
						<Label :for="`${inputPrefix}-url`">{{ t("Approved receiver URL") }}</Label>
						<Input
							:id="`${inputPrefix}-url`"
							v-model="url"
							type="url"
							dir="ltr"
							maxlength="2048"
							autocomplete="off"
							:disabled="saving"
							required
						/>
					</div>
					<div class="grid gap-1.5">
						<Label :for="`${inputPrefix}-ranges`">{{ t("Allowed IP ranges (CIDR)") }}</Label>
						<Input
							:id="`${inputPrefix}-ranges`"
							v-model="ranges"
							dir="ltr"
							maxlength="2048"
							autocomplete="off"
							:disabled="saving"
							:aria-describedby="`${inputPrefix}-help`"
							required
						/>
						<p :id="`${inputPrefix}-help`" class="text-xs text-muted-foreground">
							{{ t("Separate ranges with commas. All resolved addresses must be allowed.") }}
						</p>
					</div>
					<div class="flex flex-wrap items-center justify-end gap-2 sm:col-span-2">
						<Button
							type="submit"
							size="sm"
							:disabled="saving || reloadRequired || !url.trim() || !ranges.trim()"
						>
							{{ t(saving ? "Saving…" : editing === null ? "Add receiver" : "Save receiver") }}
						</Button>
						<Button
							v-if="editing !== null"
							type="button"
							size="sm"
							variant="ghost"
							:disabled="saving"
							@click="resetForm"
						>
							{{ t("Cancel") }}
						</Button>
					</div>
				</form>
				<p v-else class="text-sm text-muted-foreground">
					{{ t("The limit is 100 receivers per environment.") }}
				</p>
			</template>
		</div>
	</details>
</template>
