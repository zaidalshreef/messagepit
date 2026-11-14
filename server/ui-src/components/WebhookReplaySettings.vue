<script setup>
import { nextTick, onBeforeUnmount, ref, watch } from "vue";
import axios from "axios";
import { useCommon } from "../composables/useCommon";
import { t } from "../stores/locale";

const props = defineProps({ environment: { type: String, required: true } });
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
	return resolve(`/api/v1/environments/${encodeURIComponent(props.environment)}/webhook-replay-settings`);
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
	document.getElementById("replay-settings-url")?.focus();
}

function remove(index) {
	if (!window.confirm(t("Remove this receiver? New replays to it will be blocked."))) return;
	save(targets.value.filter((_, itemIndex) => itemIndex !== index));
}

watch(() => props.environment, load, { immediate: true });
onBeforeUnmount(() => controller?.abort());
</script>

<template>
	<details class="mt-3">
		<summary class="fw-semibold">{{ t("Replay receivers") }}</summary>
		<p class="text-muted mt-2">
			{{
				t("Approve the exact receiver URL and its IP ranges for this environment. Saving does not contact it.")
			}}
		</p>
		<p v-if="loading" role="status">{{ t("Loading receiver settings…") }}</p>
		<div v-if="error" class="alert alert-danger" role="alert">
			{{ t(error) }}
			<button
				v-if="reloadRequired || !mode"
				type="button"
				class="btn btn-sm btn-outline-secondary ms-2"
				@click="load"
			>
				{{ t("Reload saved settings") }}
			</button>
			<span v-if="reloadRequired" class="d-block small mt-2">{{
				t("Reloading discards your unsaved changes.")
			}}</span>
		</div>
		<p v-if="notice" class="text-success" role="status">{{ t(notice) }}</p>
		<p v-if="mode === 'external'" class="text-muted">
			{{ t("These receivers are managed in server configuration.") }}
		</p>
		<template v-else-if="mode === 'managed'">
			<p v-if="!targets.length" class="text-muted">{{ t("No replay receivers approved yet.") }}</p>
			<ul v-else class="list-unstyled">
				<li v-for="(target, index) in targets" :key="target.url" class="border-bottom py-2">
					<div class="d-flex align-items-start justify-content-between gap-2 flex-wrap">
						<div class="text-break">
							<bdi dir="ltr">{{ target.url }}</bdi
							><br /><span class="text-muted"
								><bdi dir="ltr">{{ target.allowed_ips.join(", ") }}</bdi></span
							>
						</div>
						<div class="d-flex gap-2">
							<button
								type="button"
								class="btn btn-sm btn-outline-secondary"
								:disabled="saving || reloadRequired || editing !== null"
								:aria-label="t('Edit receiver {url}', { url: target.url })"
								@click="edit(index)"
							>
								{{ t("Edit") }}
							</button>
							<button
								type="button"
								class="btn btn-sm btn-outline-danger"
								:disabled="saving || reloadRequired || editing !== null"
								:aria-label="t('Remove receiver {url}', { url: target.url })"
								@click="remove(index)"
							>
								{{ t("Remove") }}
							</button>
						</div>
					</div>
				</li>
			</ul>
			<form v-if="editing !== null || targets.length < 100" @submit.prevent="submit">
				<h5 class="h6 mt-3">{{ t(editing === null ? "Add receiver" : "Edit receiver") }}</h5>
				<label class="form-label" for="replay-settings-url">{{ t("Approved receiver URL") }}</label>
				<input
					id="replay-settings-url"
					v-model="url"
					class="form-control form-control-sm"
					type="url"
					dir="ltr"
					maxlength="2048"
					autocomplete="off"
					:disabled="saving"
					required
				/>
				<label class="form-label mt-2" for="replay-settings-ranges">{{ t("Allowed IP ranges (CIDR)") }}</label>
				<input
					id="replay-settings-ranges"
					v-model="ranges"
					class="form-control form-control-sm"
					dir="ltr"
					maxlength="2048"
					autocomplete="off"
					:disabled="saving"
					aria-describedby="replay-ranges-help"
					required
				/>
				<p id="replay-ranges-help" class="text-muted mt-1">
					{{ t("Separate ranges with commas. All resolved addresses must be allowed.") }}
				</p>
				<button
					class="btn btn-sm btn-primary"
					:disabled="saving || reloadRequired || !url.trim() || !ranges.trim()"
				>
					{{ t(saving ? "Saving…" : editing === null ? "Add receiver" : "Save receiver") }}
				</button>
				<button
					v-if="editing !== null"
					type="button"
					class="btn btn-sm btn-outline-secondary ms-2"
					:disabled="saving"
					@click="resetForm"
				>
					{{ t("Cancel") }}
				</button>
			</form>
			<p v-else class="text-muted">{{ t("The limit is 100 receivers per environment.") }}</p>
		</template>
	</details>
</template>
