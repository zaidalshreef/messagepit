<script setup>
import { computed, nextTick, onMounted, ref } from "vue";
import { onBeforeRouteLeave } from "vue-router";
import axios from "axios";
import AppLayout from "../components/AppLayout.vue";
import { useCommon } from "../composables/useCommon";
import { t } from "../stores/locale";

const { resolve } = useCommon();
const mode = ref("");
const revision = ref("");
const providers = ref([]);
const externalProviders = ref([]);
const loading = ref(true);
const saving = ref(false);
const error = ref("");
const notice = ref("");
const conflict = ref(false);
const savedDraft = ref("");
let nextKey = 0;

function model(value = {}) {
	return { key: ++nextKey, id: value.id || "", name: value.name || "", disableThinking: !!value.disable_thinking };
}

function provider(value = {}) {
	return {
		key: ++nextKey,
		id: value.id || "",
		name: value.name || "",
		type: value.type || "local",
		baseURL: value.base_url || "",
		keyEnv: value.api_key_env || "",
		allowInsecure: !!value.allow_insecure_http,
		models: value.models?.length ? value.models.map(model) : [model()],
	};
}

const draft = computed(() =>
	providers.value.map((item) => ({
		id: item.id,
		name: item.name,
		type: item.type,
		base_url: item.baseURL,
		...(item.keyEnv ? { api_key_env: item.keyEnv } : {}),
		...(item.allowInsecure ? { allow_insecure_http: true } : {}),
		models: item.models.map((entry) => ({
			id: entry.id,
			...(entry.name ? { name: entry.name } : {}),
			...(entry.disableThinking ? { disable_thinking: true } : {}),
		})),
	})),
);
const dirty = computed(() => JSON.stringify(draft.value) !== savedDraft.value);

async function load() {
	loading.value = true;
	error.value = "";
	notice.value = "";
	conflict.value = false;
	try {
		const response = await axios.get(resolve("/api/v1/ai/providers"));
		mode.value = response.data.mode;
		revision.value = response.data.revision;
		if (mode.value === "managed") {
			providers.value = response.data.providers.map(provider);
			savedDraft.value = JSON.stringify(draft.value);
		} else {
			externalProviders.value = response.data.providers;
		}
	} catch {
		mode.value = "";
		error.value = "Unable to load AI provider settings. Try again.";
	} finally {
		loading.value = false;
	}
}

async function addProvider() {
	if (providers.value.length >= 16) return;
	const item = provider({ base_url: "http://127.0.0.1:11434/v1" });
	providers.value.push(item);
	await nextTick();
	document.getElementById(`provider-name-${item.key}`)?.focus();
}

function suggestID(item) {
	if (item.id) return;
	const suggested = item.name
		.toLowerCase()
		.replace(/[^a-z0-9]+/g, "-")
		.replace(/^-+|-+$/g, "")
		.slice(0, 64);
	item.id = suggested && !/^[a-z]/.test(suggested) ? `provider-${suggested}`.slice(0, 64) : suggested;
}

async function save() {
	if (saving.value || !dirty.value) return;
	saving.value = true;
	error.value = "";
	notice.value = "";
	conflict.value = false;
	try {
		const response = await axios.put(resolve("/api/v1/ai/providers"), {
			revision: revision.value,
			providers: draft.value,
		});
		revision.value = response.data.revision;
		savedDraft.value = JSON.stringify(draft.value);
		notice.value = "AI provider settings saved. Connections have not been tested.";
	} catch (err) {
		if (err.response?.status === 409) {
			conflict.value = true;
			error.value = "AI settings changed elsewhere. Reload saved settings before trying again.";
		} else if (err.response?.status === 503 && err.response?.headers?.["retry-after"]) {
			error.value = "An AI request is in progress. Try again when it finishes.";
		} else if (err.response?.status === 400) {
			error.value = "Check the provider IDs, URLs, models and credential variables, then try again.";
		} else {
			error.value = "Unable to save AI provider settings. Try again.";
		}
	} finally {
		saving.value = false;
	}
}

onMounted(load);
onBeforeRouteLeave(() => {
	if (saving.value) {
		notice.value = "Saving provider settings. Please wait.";
		return false;
	}
	if (mode.value === "managed" && dirty.value) return window.confirm(t("Discard unsaved AI provider changes?"));
});
</script>

<template>
	<AppLayout active-tab="settings" offcanvas-id="aiProvidersOffcanvas" :show-sidebar="false">
		<main class="container-fluid devlab-workspace overflow-y-auto">
			<div class="devlab-ai-settings">
				<RouterLink to="/settings" class="devlab-back-link"
					><i class="bi bi-arrow-left" aria-hidden="true"></i> {{ t("Workspace settings") }}</RouterLink
				>
				<div class="devlab-page-heading">
					<h1>{{ t("AI providers") }}</h1>
					<p>{{ t("Choose the providers and models available for explicit AI requests.") }}</p>
				</div>
				<p v-if="loading" class="text-muted" role="status">{{ t("Loading AI provider settings…") }}</p>
				<template v-else>
					<div v-if="error" class="alert alert-danger" role="alert">
						{{ t(error) }}
						<button
							v-if="conflict || !mode"
							type="button"
							class="btn btn-sm btn-outline-secondary ms-2"
							@click="load"
						>
							{{ t(conflict ? "Reload saved settings" : "Try again") }}
						</button>
						<span v-if="conflict" class="d-block small mt-2">{{
							t("Reloading discards your unsaved changes.")
						}}</span>
					</div>
					<p v-if="notice" class="text-success" role="status">{{ t(notice) }}</p>
					<template v-if="mode === 'external'">
						<div class="alert alert-info" role="status">
							{{
								t(
									"These providers are managed by the server operator. Update the server configuration to change them.",
								)
							}}
						</div>
						<section v-for="item in externalProviders" :key="item.id" class="card mb-3">
							<div class="card-body">
								<h2 class="h5" dir="auto">{{ item.name }}</h2>
								<p class="small text-muted mb-2">
									<bdi dir="ltr">{{ item.destination }}</bdi>
								</p>
								<ul class="mb-0">
									<li v-for="entry in item.models" :key="entry.id" dir="auto">{{ entry.name }}</li>
								</ul>
							</div>
						</section>
					</template>
					<form v-else-if="mode === 'managed'" @submit.prevent="save">
						<p class="small text-muted">
							{{ t("Saving approves these choices; it does not contact or test a provider.") }}
						</p>
						<div v-if="!providers.length" class="devlab-ai-empty">
							<i class="bi bi-stars" aria-hidden="true"></i>
							<div>
								<h2 class="h6 mb-1">{{ t("No approved providers yet") }}</h2>
								<p class="small text-muted mb-0">
									{{ t("Add a local or API provider to make its models available in the inbox.") }}
								</p>
							</div>
						</div>
						<section
							v-for="(item, index) in providers"
							:key="item.key"
							class="card mb-3"
							:aria-label="t('Provider {number}', { number: index + 1 })"
						>
							<div class="card-body">
								<div class="devlab-ai-provider-heading">
									<h2 class="h5 mb-0" dir="auto">{{ item.name || t("New provider") }}</h2>
									<button
										type="button"
										class="btn btn-sm btn-outline-danger"
										:aria-label="t('Remove provider {number}', { number: index + 1 })"
										:disabled="saving"
										@click="providers.splice(index, 1)"
									>
										{{ t("Remove") }}
									</button>
								</div>
								<div class="row g-3">
									<div class="col-md-6">
										<label class="form-label" :for="`provider-name-${item.key}`">{{
											t("Provider name")
										}}</label>
										<input
											:id="`provider-name-${item.key}`"
											v-model.trim="item.name"
											class="form-control"
											maxlength="100"
											required
											dir="auto"
											:disabled="saving"
											@blur="suggestID(item)"
										/>
									</div>
									<div class="col-md-6">
										<label class="form-label" :for="`provider-id-${item.key}`">{{
											t("Provider ID")
										}}</label>
										<input
											:id="`provider-id-${item.key}`"
											v-model.trim="item.id"
											class="form-control"
											pattern="[a-z][a-z0-9_-]{0,63}"
											maxlength="64"
											required
											dir="ltr"
											:disabled="saving"
										/>
										<div class="form-text">
											{{
												t(
													"Start with a lowercase letter; use lowercase letters, numbers, hyphens or underscores.",
												)
											}}
										</div>
									</div>
									<div class="col-md-4">
										<label class="form-label" :for="`provider-type-${item.key}`">{{
											t("Provider type")
										}}</label>
										<select
											:id="`provider-type-${item.key}`"
											v-model="item.type"
											class="form-select"
											:disabled="saving"
										>
											<option value="local">{{ t("Local") }}</option>
											<option value="api">{{ t("API") }}</option>
										</select>
									</div>
									<div class="col-md-8">
										<label class="form-label" :for="`provider-url-${item.key}`">{{
											t("Base URL")
										}}</label>
										<input
											:id="`provider-url-${item.key}`"
											v-model.trim="item.baseURL"
											class="form-control"
											type="url"
											maxlength="2048"
											required
											dir="ltr"
											:disabled="saving"
										/>
									</div>
									<div class="col-12">
										<label class="form-label" :for="`provider-key-${item.key}`">{{
											t("Credential environment variable (optional)")
										}}</label>
										<input
											:id="`provider-key-${item.key}`"
											v-model.trim="item.keyEnv"
											class="form-control"
											pattern="MP_AI_KEY_[A-Z0-9_]{1,64}"
											maxlength="74"
											placeholder="MP_AI_KEY_EXAMPLE"
											autocomplete="off"
											dir="ltr"
											:disabled="saving"
										/>
										<div class="form-text">
											{{
												t(
													"Set the variable on the server before saving. Do not paste an API key here.",
												)
											}}
										</div>
									</div>
									<div class="col-12">
										<div class="form-check">
											<input
												:id="`provider-http-${item.key}`"
												v-model="item.allowInsecure"
												class="form-check-input"
												type="checkbox"
												:disabled="saving"
											/><label class="form-check-label" :for="`provider-http-${item.key}`">{{
												t("Allow HTTP to a non-local host")
											}}</label>
										</div>
										<div class="form-text">
											{{
												t("HTTP sends selected content and any credential without encryption.")
											}}
										</div>
									</div>
								</div>
								<div class="devlab-ai-models">
									<h3 class="h6">{{ t("Approved models") }}</h3>
									<div
										v-for="(entry, modelIndex) in item.models"
										:key="entry.key"
										class="devlab-ai-model"
										role="group"
										:aria-label="t('Model {number}', { number: modelIndex + 1 })"
									>
										<div class="row g-2 align-items-end">
											<div class="col-md-5">
												<label class="form-label" :for="`model-id-${entry.key}`">{{
													t("Model ID")
												}}</label
												><input
													:id="`model-id-${entry.key}`"
													v-model.trim="entry.id"
													class="form-control"
													maxlength="200"
													required
													dir="ltr"
													:disabled="saving"
												/>
											</div>
											<div class="col-md-5">
												<label class="form-label" :for="`model-name-${entry.key}`">{{
													t("Model name (optional)")
												}}</label
												><input
													:id="`model-name-${entry.key}`"
													v-model.trim="entry.name"
													class="form-control"
													maxlength="100"
													dir="auto"
													:disabled="saving"
												/>
											</div>
											<div class="col-md-2">
												<button
													type="button"
													class="btn btn-outline-secondary w-100"
													:aria-label="t('Remove model {number}', { number: modelIndex + 1 })"
													:disabled="saving || item.models.length === 1"
													@click="item.models.splice(modelIndex, 1)"
												>
													{{ t("Remove") }}
												</button>
											</div>
										</div>
										<div class="form-check mt-2">
											<input
												:id="`model-thinking-${entry.key}`"
												v-model="entry.disableThinking"
												class="form-check-input"
												type="checkbox"
												:disabled="saving"
											/><label
												class="form-check-label small"
												:for="`model-thinking-${entry.key}`"
												>{{ t("Disable thinking for compatible vLLM models") }}</label
											>
										</div>
									</div>
									<button
										type="button"
										class="btn btn-sm btn-outline-secondary mt-2"
										:disabled="saving || item.models.length >= 32"
										@click="item.models.push(model())"
									>
										{{ t("Add model") }}
									</button>
								</div>
							</div>
						</section>
						<div class="d-flex flex-wrap gap-2 mt-3">
							<button
								type="button"
								class="btn btn-outline-primary"
								:disabled="saving || providers.length >= 16"
								@click="addProvider"
							>
								{{ t("Add provider") }}
							</button>
							<button type="submit" class="btn btn-primary" :disabled="saving || !dirty">
								{{ t(saving ? "Saving…" : "Save provider settings") }}
							</button>
						</div>
					</form>
				</template>
			</div>
		</main>
	</AppLayout>
</template>
