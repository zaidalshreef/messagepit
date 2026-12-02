<script setup>
import { computed, nextTick, onMounted, ref } from "vue";
import { onBeforeRouteLeave } from "vue-router";
import axios from "axios";
import { ArrowLeft, Sparkles } from "lucide-vue-next";
import AppLayout from "../components/AppLayout.vue";
import { useCommon } from "../composables/useCommon";
import { t } from "../stores/locale";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";

const selectClass =
	"flex h-8 w-full rounded-md border border-input bg-transparent px-3 py-1 text-sm shadow-xs outline-none transition-[color,box-shadow,border-color] duration-150 ease-out focus-visible:border-ring focus-visible:ring-2 focus-visible:ring-ring/40 disabled:cursor-not-allowed disabled:opacity-50";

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
		<main class="devlab-workspace overflow-y-auto px-3 py-4 md:px-6" data-settings-panel="ai">
			<div class="devlab-ai-settings">
				<RouterLink to="/settings" class="devlab-back-link"
					><ArrowLeft class="size-4 shrink-0 rtl:-scale-x-100" aria-hidden="true" />
					{{ t("Workspace settings") }}</RouterLink
				>
				<div class="devlab-page-heading" data-settings-locale="body-localized">
					<h1>{{ t("AI providers") }}</h1>
					<p>{{ t("Choose the providers and models available for explicit AI requests.") }}</p>
					<p class="mb-0 text-xs text-muted-foreground" data-settings-locale="body-localized">
						{{
							t(
								"Advanced tool bodies are localized. Audit action or status codes and analysis finding text may remain English.",
							)
						}}
					</p>
					<p class="mb-0 mt-1 text-xs text-muted-foreground" data-settings-locale="en-pending">
						{{
							t(
								"Residual English: audit action or status codes, and spam or HTML-check finding text from analysis services.",
							)
						}}
					</p>
				</div>
				<p v-if="loading" class="text-sm text-muted-foreground" role="status">
					{{ t("Loading AI provider settings…") }}
				</p>
				<div v-else class="grid gap-4">
					<div
						v-if="error"
						class="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm"
						role="alert"
					>
						<div class="flex flex-wrap items-center gap-2">
							<span>{{ t(error) }}</span>
							<Button v-if="conflict || !mode" type="button" size="sm" variant="outline" @click="load">
								{{ t(conflict ? "Reload saved settings" : "Try again") }}
							</Button>
						</div>
						<span v-if="conflict" class="mt-2 block text-xs">{{
							t("Reloading discards your unsaved changes.")
						}}</span>
					</div>
					<p
						v-if="notice"
						class="rounded-md border border-border bg-muted/50 px-3 py-2 text-sm"
						role="status"
					>
						{{ t(notice) }}
					</p>
					<template v-if="mode === 'external'">
						<div class="rounded-md border border-border bg-muted/50 px-3 py-2 text-sm" role="status">
							{{
								t(
									"These providers are managed by the server operator. Update the server configuration to change them.",
								)
							}}
						</div>
						<section v-for="item in externalProviders" :key="item.id">
							<Card>
								<CardHeader>
									<h2 class="text-sm font-semibold tracking-tight" dir="auto">{{ item.name }}</h2>
									<p class="text-sm text-muted-foreground">
										<bdi class="font-mono text-xs" dir="ltr" translate="no">{{
											item.destination
										}}</bdi>
									</p>
								</CardHeader>
								<CardContent>
									<ul class="divide-y divide-border rounded-lg border border-border">
										<li
											v-for="entry in item.models"
											:key="entry.id"
											class="flex items-center gap-3 px-3 py-2.5 text-sm hover:bg-muted/50"
											dir="auto"
										>
											{{ entry.name }}
										</li>
									</ul>
								</CardContent>
							</Card>
						</section>
					</template>
					<form v-else-if="mode === 'managed'" class="grid gap-4" @submit.prevent="save">
						<p class="text-sm text-muted-foreground">
							{{ t("Saving approves these choices; it does not contact or test a provider.") }}
						</p>
						<div
							v-if="!providers.length"
							class="flex items-start gap-3 rounded-lg border border-dashed border-border bg-card p-4"
						>
							<span
								class="grid size-10 shrink-0 place-items-center rounded-lg bg-primary/10 text-primary"
							>
								<Sparkles class="size-5" aria-hidden="true" />
							</span>
							<div class="grid gap-1">
								<h2 class="text-sm font-semibold tracking-tight">
									{{ t("No approved providers yet") }}
								</h2>
								<p class="text-sm text-muted-foreground">
									{{ t("Add a local or API provider to make its models available in the inbox.") }}
								</p>
							</div>
						</div>
						<section
							v-for="(item, index) in providers"
							:key="item.key"
							:aria-label="t('Provider {number}', { number: index + 1 })"
						>
							<Card>
								<CardHeader class="flex-row items-center justify-between gap-4">
									<h2 class="min-w-0 break-words text-sm font-semibold tracking-tight" dir="auto">
										{{ item.name || t("New provider") }}
									</h2>
									<Button
										type="button"
										variant="ghost"
										size="sm"
										class="shrink-0 text-destructive hover:text-destructive"
										:aria-label="t('Remove provider {number}', { number: index + 1 })"
										:disabled="saving"
										@click="providers.splice(index, 1)"
									>
										{{ t("Remove") }}
									</Button>
								</CardHeader>
								<CardContent class="grid gap-4">
									<div
										class="grid gap-4 rounded-lg border border-border bg-muted/30 p-4 sm:grid-cols-2"
									>
										<div class="grid gap-1.5">
											<Label :for="`provider-name-${item.key}`">{{ t("Provider name") }}</Label>
											<Input
												:id="`provider-name-${item.key}`"
												v-model.trim="item.name"
												maxlength="100"
												required
												dir="auto"
												:disabled="saving"
												@blur="suggestID(item)"
											/>
										</div>
										<div class="grid gap-1.5">
											<Label :for="`provider-id-${item.key}`">{{ t("Provider ID") }}</Label>
											<Input
												:id="`provider-id-${item.key}`"
												v-model.trim="item.id"
												pattern="[a-z][a-z0-9_-]{0,63}"
												maxlength="64"
												required
												dir="ltr"
												:disabled="saving"
											/>
											<p class="text-xs text-muted-foreground">
												{{
													t(
														"Start with a lowercase letter; use lowercase letters, numbers, hyphens or underscores.",
													)
												}}
											</p>
										</div>
										<div class="grid gap-1.5">
											<Label :for="`provider-type-${item.key}`">{{ t("Provider type") }}</Label>
											<select
												:id="`provider-type-${item.key}`"
												v-model="item.type"
												:class="selectClass"
												:disabled="saving"
											>
												<option value="local">{{ t("Local") }}</option>
												<option value="api">{{ t("API") }}</option>
											</select>
										</div>
										<div class="grid gap-1.5">
											<Label :for="`provider-url-${item.key}`">{{ t("Base URL") }}</Label>
											<Input
												:id="`provider-url-${item.key}`"
												v-model.trim="item.baseURL"
												type="url"
												maxlength="2048"
												required
												dir="ltr"
												:disabled="saving"
											/>
										</div>
										<div class="grid gap-1.5 sm:col-span-2">
											<Label :for="`provider-key-${item.key}`">{{
												t("Credential environment variable (optional)")
											}}</Label>
											<Input
												:id="`provider-key-${item.key}`"
												v-model.trim="item.keyEnv"
												pattern="MP_AI_KEY_[A-Z0-9_]{1,64}"
												maxlength="74"
												placeholder="MP_AI_KEY_EXAMPLE"
												autocomplete="off"
												dir="ltr"
												:disabled="saving"
											/>
											<p class="text-xs text-muted-foreground">
												{{
													t(
														"Set the variable on the server before saving. Do not paste an API key here.",
													)
												}}
											</p>
										</div>
										<div class="grid gap-1.5 sm:col-span-2">
											<label
												class="flex items-center gap-2 text-sm"
												:for="`provider-http-${item.key}`"
											>
												<input
													:id="`provider-http-${item.key}`"
													v-model="item.allowInsecure"
													class="size-4 rounded border-input accent-[var(--primary)]"
													type="checkbox"
													:disabled="saving"
												/>{{ t("Allow HTTP to a non-local host") }}
											</label>
											<p class="text-xs text-muted-foreground">
												{{
													t(
														"HTTP sends selected content and any credential without encryption.",
													)
												}}
											</p>
										</div>
									</div>
									<div class="grid gap-3">
										<h3 class="text-sm font-semibold tracking-tight">{{ t("Approved models") }}</h3>
										<div
											v-for="(entry, modelIndex) in item.models"
											:key="entry.key"
											class="grid gap-4 rounded-lg border border-border bg-muted/30 p-4"
											role="group"
											:aria-label="t('Model {number}', { number: modelIndex + 1 })"
										>
											<div
												class="grid gap-4 sm:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto] sm:items-end"
											>
												<div class="grid gap-1.5">
													<Label :for="`model-id-${entry.key}`">{{ t("Model ID") }}</Label>
													<Input
														:id="`model-id-${entry.key}`"
														v-model.trim="entry.id"
														maxlength="200"
														required
														dir="ltr"
														:disabled="saving"
													/>
												</div>
												<div class="grid gap-1.5">
													<Label :for="`model-name-${entry.key}`">{{
														t("Model name (optional)")
													}}</Label>
													<Input
														:id="`model-name-${entry.key}`"
														v-model.trim="entry.name"
														maxlength="100"
														dir="auto"
														:disabled="saving"
													/>
												</div>
												<Button
													type="button"
													variant="outline"
													size="sm"
													:aria-label="t('Remove model {number}', { number: modelIndex + 1 })"
													:disabled="saving || item.models.length === 1"
													@click="item.models.splice(modelIndex, 1)"
												>
													{{ t("Remove") }}
												</Button>
											</div>
											<label
												class="flex items-center gap-2 text-sm"
												:for="`model-thinking-${entry.key}`"
											>
												<input
													:id="`model-thinking-${entry.key}`"
													v-model="entry.disableThinking"
													class="size-4 rounded border-input accent-[var(--primary)]"
													type="checkbox"
													:disabled="saving"
												/>{{ t("Disable thinking for compatible vLLM models") }}
											</label>
										</div>
										<div>
											<Button
												type="button"
												variant="outline"
												size="sm"
												:disabled="saving || item.models.length >= 32"
												@click="item.models.push(model())"
											>
												{{ t("Add model") }}
											</Button>
										</div>
									</div>
								</CardContent>
							</Card>
						</section>
						<div class="flex flex-wrap items-center gap-2">
							<Button
								type="button"
								variant="outline"
								size="sm"
								:disabled="saving || providers.length >= 16"
								@click="addProvider"
							>
								{{ t("Add provider") }}
							</Button>
							<Button type="submit" size="sm" :disabled="saving || !dirty">
								{{ t(saving ? "Saving…" : "Save provider settings") }}
							</Button>
						</div>
					</form>
				</div>
			</div>
		</main>
	</AppLayout>
</template>
