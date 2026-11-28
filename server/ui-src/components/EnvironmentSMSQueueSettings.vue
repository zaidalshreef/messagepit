<script>
const uncertainEnvironments = new Set();
</script>

<script setup>
import { computed, onBeforeUnmount, ref, watch } from "vue";
import axios from "axios";
import { onBeforeRouteLeave } from "vue-router";
import { useCommon } from "../composables/useCommon";
import { t } from "../stores/locale";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { signedOut, signOutPending, signOutUnknown, suppressSignOutUnload } from "../stores/session";

const props = defineProps({
	environment: { type: Object, required: true },
	canManage: { type: Boolean, default: false },
	scopePending: { type: Boolean, default: false },
});
const { resolve } = useCommon();
const revision = ref("");
const hold = ref("");
const validity = ref("");
const loading = ref(false);
const saving = ref(false);
const loaded = ref(false);
const reloadRequired = ref(false);
const error = ref("");
const notice = ref("");
const savedHold = ref("");
const savedValidity = ref("");
const panel = ref(null);
const dirty = computed(
	() =>
		loaded.value &&
		(String(hold.value) !== String(savedHold.value) || String(validity.value) !== String(savedValidity.value)),
);
const disabled = computed(
	() =>
		loading.value ||
		saving.value ||
		!loaded.value ||
		reloadRequired.value ||
		props.scopePending ||
		signOutPending.value ||
		signedOut.value ||
		signOutUnknown.value,
);
let controller = null;
let version = 0;
let saveEnvironment = "";

function endpoint() {
	return resolve(`/api/v1/environments/${encodeURIComponent(props.environment.id)}/sms-queue-settings`);
}

function validSeconds(value) {
	return Number.isInteger(value) && value >= 0 && value <= 36000;
}

function validResponse(data) {
	return (
		data &&
		typeof data.revision === "string" &&
		data.revision.length > 0 &&
		validSeconds(data.hold_seconds) &&
		validSeconds(data.default_validity_seconds)
	);
}

function startRequest() {
	controller?.abort();
	controller = new AbortController();
	return { version: ++version, controller };
}

function current(request) {
	return request.version === version && !request.controller.signal.aborted;
}

async function load(review = false) {
	if (!props.canManage) return;
	const request = startRequest();
	loading.value = true;
	saving.value = false;
	loaded.value = false;
	error.value = "";
	notice.value = "";
	try {
		const { data } = await axios.get(endpoint(), {
			signal: request.controller.signal,
			headers: { "Cache-Control": "no-cache" },
			timeout: 10000,
		});
		if (!current(request)) return;
		if (!validResponse(data)) throw new Error("Invalid SMS queue settings");
		revision.value = data.revision;
		hold.value = data.hold_seconds;
		validity.value = data.default_validity_seconds;
		savedHold.value = data.hold_seconds;
		savedValidity.value = data.default_validity_seconds;
		loaded.value = true;
		const wasUncertain = uncertainEnvironments.has(props.environment.id);
		if (review) uncertainEnvironments.delete(props.environment.id);
		reloadRequired.value = uncertainEnvironments.has(props.environment.id);
		if (reloadRequired.value) {
			error.value = "An interrupted SMS queue save may have been applied. Reload saved settings before saving.";
		} else if (review && wasUncertain) {
			notice.value =
				"Settings reloaded. An earlier save may still finish; reload again if another change is reported.";
		}
	} catch {
		if (current(request)) error.value = "Unable to load SMS queue settings. Check access and try again.";
	} finally {
		if (current(request)) loading.value = false;
	}
}

async function save() {
	if (!props.canManage || disabled.value || !dirty.value) return;
	const holdSeconds = Number(hold.value);
	const defaultValiditySeconds = Number(validity.value);
	if (
		String(hold.value).trim() === "" ||
		String(validity.value).trim() === "" ||
		!validSeconds(holdSeconds) ||
		!validSeconds(defaultValiditySeconds)
	) {
		error.value = "Enter a whole number from 0 to 36,000 seconds for each setting.";
		notice.value = "";
		return;
	}
	const request = startRequest();
	saveEnvironment = props.environment.id;
	saving.value = true;
	error.value = "";
	notice.value = "";
	try {
		const { data } = await axios.put(
			endpoint(),
			{ revision: revision.value, hold_seconds: holdSeconds, default_validity_seconds: defaultValiditySeconds },
			{ signal: request.controller.signal, timeout: 10000 },
		);
		if (!current(request)) return;
		if (
			!validResponse(data) ||
			data.hold_seconds !== holdSeconds ||
			data.default_validity_seconds !== defaultValiditySeconds
		) {
			throw new Error("Invalid SMS queue settings response");
		}
		revision.value = data.revision;
		hold.value = data.hold_seconds;
		validity.value = data.default_validity_seconds;
		savedHold.value = data.hold_seconds;
		savedValidity.value = data.default_validity_seconds;
		uncertainEnvironments.delete(saveEnvironment);
		notice.value = "SMS queue settings saved for new messages.";
	} catch (failure) {
		if (!current(request)) return;
		notice.value = "";
		const status = failure.response?.status;
		if (!status || status >= 500 || status === 408 || status === 429) uncertainEnvironments.add(saveEnvironment);
		reloadRequired.value = status !== 400;
		error.value =
			status === 409
				? "SMS queue settings changed elsewhere. Reload before saving."
				: status === 400
					? "Enter a whole number from 0 to 36,000 seconds for each setting."
					: "Could not confirm the SMS queue settings. Reload before saving.";
	} finally {
		if (current(request)) {
			saving.value = false;
			saveEnvironment = "";
		}
	}
}

function interruptedSave() {
	if (saving.value && saveEnvironment) uncertainEnvironments.add(saveEnvironment);
}

function confirmScopeChange() {
	if (signOutPending.value) {
		notice.value = "Wait for sign-out to finish before leaving.";
		panel.value?.closest("details")?.setAttribute("open", "");
		return false;
	}
	if (saving.value) {
		notice.value = "Wait for the SMS queue settings save to finish before leaving.";
		panel.value?.closest("details")?.setAttribute("open", "");
		return false;
	}
	if (uncertainEnvironments.has(props.environment.id)) {
		return window.confirm(t("The SMS queue settings save may have been applied. Leave before reviewing it?"));
	}
	return !dirty.value || window.confirm(t("Discard unsaved SMS queue settings?"));
}

function protectDraft(event) {
	if (!dirty.value && !saving.value && !uncertainEnvironments.has(props.environment.id)) return;
	if (suppressSignOutUnload(event)) return;
	interruptedSave();
	event.preventDefault();
	event.returnValue = "";
}

function beforeSignOut(event) {
	if (!event.defaultPrevented && !confirmScopeChange()) event.preventDefault();
}

defineExpose({ confirmScopeChange });
onBeforeRouteLeave(confirmScopeChange);
window.addEventListener("beforeunload", protectDraft);
window.addEventListener("devlab-before-sign-out", beforeSignOut);

watch(
	() => [props.environment.id, props.canManage],
	() => {
		interruptedSave();
		controller?.abort();
		version++;
		revision.value = "";
		saveEnvironment = "";
		hold.value = "";
		validity.value = "";
		loading.value = false;
		saving.value = false;
		loaded.value = false;
		reloadRequired.value = false;
		error.value = "";
		notice.value = "";
		if (props.canManage) load();
	},
	{ immediate: true },
);
onBeforeUnmount(() => {
	interruptedSave();
	version++;
	controller?.abort();
	window.removeEventListener("beforeunload", protectDraft);
	window.removeEventListener("devlab-before-sign-out", beforeSignOut);
});
</script>

<template>
	<section ref="panel" class="mt-4" aria-labelledby="sms-queue-settings-title">
		<Card>
			<CardHeader class="flex-row items-start justify-between gap-4">
				<div class="grid gap-1.5">
					<h2 id="sms-queue-settings-title" class="text-sm font-semibold tracking-tight">
						{{ t("Simulated SMS queue") }}
					</h2>
					<p class="text-sm text-muted-foreground">
						{{
							t(
								"These test settings apply only to new SMS messages. A hold longer than the validity period can simulate queue expiry. No SMS is sent.",
							)
						}}
					</p>
				</div>
			</CardHeader>
			<CardContent class="grid gap-4">
				<p v-if="!canManage" class="text-sm text-muted-foreground">
					{{ t("Ask a workspace administrator to manage SMS queue settings.") }}
				</p>
				<template v-else>
					<p v-if="loading" class="text-sm text-muted-foreground" role="status">
						{{ t("Loading SMS queue settings…") }}
					</p>
					<form
						class="grid gap-4 rounded-lg border border-border bg-muted/30 p-4 sm:grid-cols-2"
						@submit.prevent="save"
					>
						<div class="grid gap-1.5">
							<Label for="sms-queue-hold">{{ t("Simulated SMS queue hold (seconds)") }}</Label>
							<Input
								id="sms-queue-hold"
								v-model="hold"
								type="number"
								min="0"
								max="36000"
								step="1"
								required
								:disabled="disabled"
								aria-describedby="sms-queue-hold-help"
							/>
							<p id="sms-queue-hold-help" class="text-xs text-muted-foreground">
								{{ t("Use 0 for no hold. The hold applies to new messages with a validity period.") }}
							</p>
						</div>
						<div class="grid gap-1.5">
							<Label for="sms-queue-validity">{{ t("Default validity period (seconds)") }}</Label>
							<Input
								id="sms-queue-validity"
								v-model="validity"
								type="number"
								min="0"
								max="36000"
								step="1"
								required
								:disabled="disabled"
								aria-describedby="sms-queue-validity-help"
							/>
							<p id="sms-queue-validity-help" class="text-xs text-muted-foreground">
								{{
									t(
										"Use 0 to leave messages without a validity period unchanged. An explicit period takes precedence.",
									)
								}}
							</p>
						</div>
						<div class="flex justify-end sm:col-span-2">
							<Button type="submit" size="sm" variant="outline" :disabled="disabled || !dirty">
								{{ t(saving ? "Saving…" : "Save queue settings") }}
							</Button>
						</div>
					</form>
					<p
						v-if="notice"
						class="rounded-md border border-border bg-muted/50 px-3 py-2 text-sm"
						role="status"
					>
						{{ t(notice) }}
					</p>
					<div
						v-if="error"
						class="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm"
						role="alert"
					>
						<div class="flex flex-wrap items-center gap-2">
							<span>{{ t(error) }}</span>
							<Button
								v-if="reloadRequired || !loaded"
								type="button"
								size="sm"
								variant="outline"
								:disabled="
									loading || saving || scopePending || signOutPending || signedOut || signOutUnknown
								"
								@click="load(true)"
							>
								{{ t("Reload saved settings") }}
							</Button>
						</div>
						<span v-if="reloadRequired && dirty" class="mt-2 block text-xs">{{
							t("Reloading discards your unsaved changes.")
						}}</span>
					</div>
				</template>
			</CardContent>
		</Card>
	</section>
</template>
