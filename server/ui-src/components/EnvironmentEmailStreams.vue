<script setup>
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import { onBeforeRouteLeave } from "vue-router";
import axios from "axios";
import { ChevronDown } from "lucide-vue-next";
import EnvironmentSuppressions from "./EnvironmentSuppressions.vue";
import { useCommon } from "../composables/useCommon";
import { t } from "../stores/locale";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { signedOut, signOutPending, signOutUnknown, suppressSignOutUnload } from "../stores/session";

const props = defineProps({
	environment: { type: Object, required: true },
	canWrite: { type: Boolean, default: false },
	scopePending: { type: Boolean, default: false },
});
const { resolve } = useCommon();
const endpoint = resolve(`/api/v1/environments/${encodeURIComponent(props.environment.id)}/email-streams`);
const controller = new AbortController();
const streams = ref([]);
const loading = ref(false);
const loaded = ref(false);
const busy = ref(false);
const needsReload = ref(false);
const needsReview = ref(false);
const uncertain = ref(false);
const error = ref("");
const notice = ref("");
const mode = ref("");
const baseline = ref("");
const streamPanel = ref(null);
const suppressionSettings = ref(null);
const draft = ref({ id: "", name: "", description: "", revision: 0, archived: false });
const draftValue = () =>
	JSON.stringify({ id: draft.value.id, name: draft.value.name, description: draft.value.description });
const dirty = computed(() => !!mode.value && draftValue() !== baseline.value);
const recipientPending = computed(() => suppressionSettings.value?.hasPendingWrite() || false);
const recipientUncertain = computed(() => suppressionSettings.value?.hasUnconfirmedWrite() || false);
const encoder = new TextEncoder();
const nameBytes = computed(() => encoder.encode(draft.value.name.trim()).length);
const descriptionBytes = computed(() => encoder.encode(draft.value.description).length);
const nameTooLong = computed(() => nameBytes.value > 200);
const descriptionTooLong = computed(() => descriptionBytes.value > 1000);

async function load(successMessage = "") {
	if (loading.value) return;
	loading.value = true;
	try {
		const response = await axios.get(endpoint, {
			signal: controller.signal,
			headers: { "Cache-Control": "no-cache" },
		});
		if (controller.signal.aborted) return;
		if (!Array.isArray(response.data?.streams) || !response.data.streams.some((item) => item.id === "outbound")) {
			throw new Error("Invalid stream list");
		}
		streams.value = response.data.streams;
		loaded.value = true;
		needsReload.value = false;
		uncertain.value = false;
		error.value = needsReview.value
			? "The list is updated. Select Edit again to review the current stream before saving."
			: "";
		notice.value = successMessage;
	} catch {
		if (!controller.signal.aborted) {
			loaded.value = false;
			error.value = successMessage
				? "The stream was saved, but the list could not be loaded. Reload the list."
				: "Unable to load email streams. Try again.";
		}
	} finally {
		if (!controller.signal.aborted) loading.value = false;
	}
}

function startCreate() {
	mode.value = "create";
	draft.value = { id: "", name: "", description: "", revision: 0, archived: false };
	baseline.value = draftValue();
	needsReview.value = false;
	error.value = "";
	notice.value = "";
}

function startEdit(stream) {
	if (dirty.value && !window.confirm(t("Discard unsaved stream changes?"))) return;
	mode.value = "edit";
	draft.value = {
		id: stream.id,
		name: stream.name,
		description: stream.description,
		revision: stream.revision,
		archived: stream.archived,
	};
	baseline.value = draftValue();
	needsReview.value = false;
	error.value = "";
	notice.value = "";
}

function cancelEdit() {
	mode.value = "";
	needsReview.value = false;
	if (!needsReload.value) error.value = "";
}

async function save(stream = null) {
	if (
		!props.canWrite ||
		props.scopePending ||
		busy.value ||
		loading.value ||
		!loaded.value ||
		needsReload.value ||
		needsReview.value ||
		recipientPending.value ||
		recipientUncertain.value
	)
		return;
	if (!stream && (nameTooLong.value || descriptionTooLong.value)) {
		error.value = "Check the stream details and try again.";
		return;
	}
	const value = stream || draft.value;
	const creating = !stream && mode.value === "create";
	busy.value = true;
	error.value = "";
	notice.value = "";
	try {
		if (creating) {
			await axios.post(
				endpoint,
				{ id: value.id.trim(), name: value.name.trim(), description: value.description },
				{ signal: controller.signal },
			);
		} else {
			await axios.put(
				`${endpoint}/${encodeURIComponent(value.id)}`,
				{
					name: value.name.trim(),
					description: value.description,
					revision: value.revision,
					archived: value.archived,
				},
				{ signal: controller.signal },
			);
		}
		if (controller.signal.aborted) return;
		mode.value = "";
		await load("Email stream saved.");
	} catch (failure) {
		if (controller.signal.aborted) return;
		const status = failure.response?.status;
		if (status === 409) {
			needsReload.value = true;
			uncertain.value = false;
			needsReview.value = !creating && mode.value === "edit";
			error.value = creating
				? "This stream ID already exists or the stream limit was reached. Reload the list before trying again."
				: "This stream changed elsewhere. Reload the list and review it before trying again.";
		} else if (status === 400 || status === 422) {
			error.value = "Check the stream details and try again.";
		} else if (status >= 400 && status < 500 && status !== 408 && status !== 429) {
			error.value = "Unable to save the stream. Check your access and try again.";
		} else {
			needsReload.value = true;
			uncertain.value = true;
			needsReview.value = !creating && mode.value === "edit";
			error.value = "Could not confirm the change. Reload the list and review it before trying again.";
		}
	} finally {
		if (!controller.signal.aborted) busy.value = false;
	}
}

function confirmScopeChange() {
	if (busy.value || recipientPending.value) {
		notice.value = "Wait for the current change to finish before switching.";
		if (streamPanel.value) streamPanel.value.open = true;
		return false;
	}
	if (uncertain.value || recipientUncertain.value) {
		return window.confirm(
			t("The last change may have been saved. Leave before reviewing it and discard any unsaved stream changes?"),
		);
	}
	return !dirty.value || window.confirm(t("Discard unsaved stream changes?"));
}

function protectDraft(event) {
	if (!dirty.value && !busy.value && !recipientPending.value && !uncertain.value && !recipientUncertain.value) return;
	if (suppressSignOutUnload(event)) return;
	event.preventDefault();
	event.returnValue = "";
}

function beforeSignOut(event) {
	if (!event.defaultPrevented && !confirmScopeChange()) event.preventDefault();
}

defineExpose({ confirmScopeChange });
window.addEventListener("beforeunload", protectDraft);
window.addEventListener("devlab-before-sign-out", beforeSignOut);
onBeforeRouteLeave(confirmScopeChange);
onMounted(load);
onBeforeUnmount(() => {
	window.removeEventListener("beforeunload", protectDraft);
	window.removeEventListener("devlab-before-sign-out", beforeSignOut);
	controller.abort();
});
</script>

<template>
	<details
		ref="streamPanel"
		class="group mt-3 rounded-lg border border-border bg-card"
		:inert="signOutPending || signedOut || signOutUnknown"
	>
		<summary
			class="flex cursor-pointer list-none items-center justify-between gap-2 px-4 py-3 text-sm font-medium [&::-webkit-details-marker]:hidden"
		>
			{{ t("Email streams") }}
			<ChevronDown
				class="size-4 text-muted-foreground transition-transform duration-200 group-open:rotate-180 motion-reduce:transition-none"
				aria-hidden="true"
			/>
		</summary>
		<section class="grid gap-4 border-t border-border p-4" :aria-label="t('Email streams')">
			<div class="flex flex-wrap items-start justify-between gap-3">
				<div class="grid min-w-0 flex-1 gap-1.5 text-sm text-muted-foreground">
					<p>
						{{
							t(
								"Streams keep recipient lists separate in this environment. SMTP uses the default stream; supported email APIs can choose a named stream. This is local simulation; no email is delivered.",
							)
						}}
					</p>
					<p>
						{{
							t(
								"Archived streams keep their recipient lists, but sends to them are rejected. The default stream cannot be archived.",
							)
						}}
					</p>
				</div>
				<Button
					v-if="loaded && canWrite && !mode"
					type="button"
					size="sm"
					:disabled="busy || loading || scopePending || recipientPending || recipientUncertain || needsReload"
					@click="startCreate"
				>
					{{ t("Create stream") }}
				</Button>
			</div>
			<p v-if="loading" class="text-sm text-muted-foreground" role="status">
				{{ t("Loading email streams…") }}
			</p>
			<p v-else-if="busy" class="text-sm text-muted-foreground" role="status">{{ t("Saving changes…") }}</p>
			<p v-if="recipientUncertain" class="text-sm text-muted-foreground">
				{{ t("Reload the recipient list before changing streams.") }}
			</p>
			<p
				v-if="error"
				class="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm"
				role="alert"
			>
				{{ t(error) }}
			</p>
			<p v-if="notice" class="rounded-md border border-border bg-muted/50 px-3 py-2 text-sm" role="status">
				{{ t(notice) }}
			</p>
			<div v-if="(!loaded || needsReload) && !loading">
				<Button
					type="button"
					variant="outline"
					size="sm"
					:disabled="busy || scopePending || recipientPending || recipientUncertain"
					@click="load()"
				>
					{{ t("Reload list") }}
				</Button>
			</div>
			<template v-if="loaded">
				<ul class="divide-y divide-border rounded-lg border border-border">
					<li
						v-for="stream in streams"
						:key="stream.id"
						class="flex items-center gap-3 px-3 py-2.5 text-sm transition-colors hover:bg-muted/50"
					>
						<div class="min-w-0 flex-1 break-words">
							<div class="flex flex-wrap items-center gap-2">
								<strong
									><bdi dir="auto">{{ stream.name }}</bdi></strong
								>
								<span class="font-mono text-xs text-muted-foreground" translate="no"
									><bdi dir="ltr">{{ stream.id }}</bdi></span
								>
								<Badge v-if="stream.id === 'outbound'" variant="secondary">{{ t("Default") }}</Badge>
								<Badge v-if="stream.archived" variant="secondary">{{ t("Archived") }}</Badge>
							</div>
							<p v-if="stream.description" class="text-sm text-muted-foreground" dir="auto">
								{{ stream.description }}
							</p>
						</div>
						<div v-if="canWrite" class="flex shrink-0 flex-wrap items-center gap-1">
							<Button
								type="button"
								variant="outline"
								size="xs"
								:disabled="
									busy ||
									loading ||
									scopePending ||
									recipientPending ||
									recipientUncertain ||
									needsReload ||
									(!!mode && !needsReview)
								"
								:aria-label="t('Edit {name}', { name: stream.name })"
								@click="startEdit(stream)"
							>
								{{ t("Edit") }}
							</Button>
							<Button
								v-if="stream.id !== 'outbound'"
								type="button"
								variant="ghost"
								size="xs"
								:disabled="
									busy ||
									loading ||
									scopePending ||
									recipientPending ||
									recipientUncertain ||
									needsReload ||
									!!mode
								"
								:aria-label="
									stream.archived
										? t('Restore {name}', { name: stream.name })
										: t('Archive {name}', { name: stream.name })
								"
								@click="save({ ...stream, archived: !stream.archived })"
							>
								{{ stream.archived ? t("Restore") : t("Archive") }}
							</Button>
						</div>
					</li>
				</ul>
				<form
					v-if="canWrite && mode"
					class="grid gap-4 rounded-lg border border-border bg-muted/30 p-4"
					@submit.prevent="save()"
				>
					<div class="grid gap-1">
						<h3 class="text-sm font-semibold tracking-tight">
							{{ mode === "create" ? t("Create stream") : t("Edit stream") }}
						</h3>
						<p class="text-sm text-muted-foreground">
							{{
								t(
									"Names and descriptions are measured in UTF-8 bytes; Arabic letters can use more than one byte.",
								)
							}}
						</p>
					</div>
					<div class="grid gap-4 sm:grid-cols-2">
						<div class="grid gap-1.5">
							<Label for="email-stream-id">{{ t("Stream ID") }}</Label>
							<Input
								id="email-stream-id"
								v-model="draft.id"
								dir="ltr"
								maxlength="30"
								pattern="[A-Za-z][A-Za-z0-9_.\-]{0,29}"
								:disabled="mode === 'edit' || busy || scopePending"
								aria-describedby="email-stream-id-help"
								required
							/>
							<p id="email-stream-id-help" class="text-xs text-muted-foreground">
								{{
									t(
										"Start with an English letter. Use up to 30 English letters, numbers, periods, hyphens or underscores. The ID cannot be changed later.",
									)
								}}
							</p>
						</div>
						<div class="grid gap-1.5">
							<Label for="email-stream-name">{{ t("Stream name") }}</Label>
							<Input
								id="email-stream-name"
								v-model="draft.name"
								maxlength="200"
								:disabled="busy || scopePending"
								:aria-invalid="nameTooLong"
								aria-describedby="email-stream-name-help"
								required
							/>
							<p id="email-stream-name-help" class="text-xs text-muted-foreground">
								{{ t("{count} / 200 UTF-8 bytes", { count: nameBytes }) }}
							</p>
							<p v-if="nameTooLong" class="text-xs text-destructive" role="alert">
								{{ t("Stream name exceeds 200 UTF-8 bytes.") }}
							</p>
						</div>
					</div>
					<div class="grid gap-1.5">
						<Label for="email-stream-description">{{ t("Description (optional)") }}</Label>
						<Textarea
							id="email-stream-description"
							v-model="draft.description"
							rows="2"
							maxlength="1000"
							:disabled="busy || scopePending"
							:aria-invalid="descriptionTooLong"
							aria-describedby="email-stream-description-help"
						/>
						<p id="email-stream-description-help" class="text-xs text-muted-foreground">
							{{ t("{count} / 1,000 UTF-8 bytes", { count: descriptionBytes }) }}
						</p>
						<p v-if="descriptionTooLong" class="text-xs text-destructive" role="alert">
							{{ t("Description exceeds 1,000 UTF-8 bytes.") }}
						</p>
					</div>
					<div class="flex flex-wrap gap-2">
						<Button
							type="submit"
							size="sm"
							:disabled="
								busy ||
								loading ||
								scopePending ||
								recipientPending ||
								recipientUncertain ||
								needsReload ||
								needsReview ||
								!draft.name.trim() ||
								nameTooLong ||
								descriptionTooLong
							"
						>
							{{ t("Save stream") }}
						</Button>
						<Button
							type="button"
							variant="outline"
							size="sm"
							:disabled="busy || scopePending"
							@click="cancelEdit"
						>
							{{ t("Cancel") }}
						</Button>
					</div>
				</form>
			</template>
		</section>
	</details>
	<EnvironmentSuppressions
		v-if="loaded"
		ref="suppressionSettings"
		:environment="environment"
		:can-write="canWrite && !busy && !scopePending"
		:streams="streams"
	/>
</template>
