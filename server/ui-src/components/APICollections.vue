<script setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import axios from "axios";
import { Braces } from "lucide-vue-next";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { useCommon } from "../composables/useCommon";
import { t } from "../stores/locale";

const selectClass =
	"flex h-8 w-full rounded-md border border-input bg-transparent px-3 py-1 text-sm shadow-xs outline-none transition-[color,box-shadow,border-color] duration-150 ease-out focus-visible:border-ring focus-visible:ring-2 focus-visible:ring-ring/40 disabled:cursor-not-allowed disabled:opacity-50";

const props = defineProps({
	projectId: { type: String, required: true },
	canWrite: { type: Boolean, default: false },
});
const { resolve } = useCommon();
const collections = ref([]);
const selectedID = ref("");
const selected = computed(() => collections.value.find((item) => item.id === selectedID.value) || null);
const loading = ref(true);
const saving = ref(false);
const running = ref("");
const deleting = ref("");
const error = ref("");
const notice = ref("");
const collectionName = ref("");
const creating = ref(false);
const requestID = ref("");
const editingRequest = ref(false);
const requestForm = ref(newRequest());
const baseURL = ref(window.location.origin);
const runtimeAuthorization = ref("");
const runtimeCredentialHeader = ref("Authorization");
const result = ref(null);
const fileInput = ref(null);
const controller = new AbortController();
let runController = null;

function newRequest() {
	return { name: "", method: "GET", url: "{{baseUrl}}/api/v1/me", headers: [], body: "" };
}

function endpoint() {
	return resolve(`/api/v1/projects/${encodeURIComponent(props.projectId)}/api-collections`);
}

function selectCollection(item) {
	selectedID.value = item.id;
	collectionName.value = item.name;
	requestID.value = "";
	editingRequest.value = false;
	requestForm.value = newRequest();
	runtimeAuthorization.value = "";
	result.value = null;
	error.value = "";
	notice.value = "";
}

function showError(message) {
	error.value = message;
	notice.value = "";
}

async function load() {
	loading.value = true;
	error.value = "";
	try {
		const response = await axios.get(endpoint(), { signal: controller.signal });
		collections.value = response.data.collections;
		const current = collections.value.find((item) => item.id === selectedID.value);
		if (current) selectCollection(current);
		else if (collections.value.length) selectCollection(collections.value[0]);
		else selectedID.value = "";
		return true;
	} catch {
		if (!controller.signal.aborted) showError("Unable to load API collections. Try again.");
		return false;
	} finally {
		if (!controller.signal.aborted) loading.value = false;
	}
}

function requestFields(request) {
	return {
		id: request.id || "",
		name: request.name,
		method: request.method,
		url: request.url,
		headers: (request.headers || []).map(({ name, value }) => ({ name, value })),
		body: request.body || "",
	};
}

function editRequest(request = null) {
	requestID.value = request?.id || "";
	requestForm.value = request
		? {
				...requestFields(request),
				headersText: (request.headers || []).map(({ name, value }) => `${name}: ${value}`).join("\n"),
			}
		: newRequest();
	editingRequest.value = true;
	result.value = null;
	error.value = "";
	notice.value = "";
}

function cancelRequest() {
	requestID.value = "";
	editingRequest.value = false;
	requestForm.value = newRequest();
	showError("");
}

function parseHeaders(text) {
	return text
		.split("\n")
		.map((line) => line.trim())
		.filter(Boolean)
		.map((line) => {
			const separator = line.indexOf(":");
			if (separator < 1) throw new Error("Enter each header as Name: value.");
			return { name: line.slice(0, separator).trim(), value: line.slice(separator + 1).trim() };
		});
}

function requestInput() {
	return {
		id: requestID.value,
		name: requestForm.value.name,
		method: requestForm.value.method,
		url: requestForm.value.url,
		headers: parseHeaders(requestForm.value.headersText || ""),
		body: requestForm.value.body,
	};
}

async function saveCollection(nextRequests, name = collectionName.value) {
	if (!selected.value || saving.value) return;
	saving.value = true;
	showError("");
	notice.value = "";
	try {
		const response = await axios.put(
			`${endpoint()}/${encodeURIComponent(selected.value.id)}`,
			{ name, requests: nextRequests },
			{ signal: controller.signal },
		);
		collections.value = collections.value.map((item) =>
			item.id === selectedID.value ? response.data.collection : item,
		);
		selectCollection(response.data.collection);
		notice.value = "API collection saved.";
	} catch (failure) {
		if (!controller.signal.aborted) {
			showError(
				failure?.response?.status === 400
					? "Check the request name, method, URL, headers and body. Credentials cannot be saved in a collection."
					: failure?.response?.status === 404
						? "This project or collection is no longer available. Refresh the list."
						: "Unable to save the API collection. Try again.",
			);
		}
	} finally {
		if (!controller.signal.aborted) saving.value = false;
	}
}

async function saveRequest() {
	if (!selected.value || saving.value) return;
	if (["GET", "HEAD"].includes(requestForm.value.method) && requestForm.value.body) {
		showError("GET and HEAD requests cannot include a body.");
		return;
	}
	let input;
	try {
		input = requestInput();
	} catch (failure) {
		showError(failure.message);
		return;
	}
	const requests = [...selected.value.requests];
	const index = requests.findIndex((item) => item.id === requestID.value);
	if (index >= 0) requests[index] = input;
	else requests.push(input);
	await saveCollection(requests);
}

async function createCollection() {
	if (!props.canWrite || saving.value || !collectionName.value.trim()) return;
	saving.value = true;
	showError("");
	try {
		const response = await axios.post(
			endpoint(),
			{ name: collectionName.value, requests: [] },
			{ signal: controller.signal },
		);
		collections.value.push(response.data.collection);
		creating.value = false;
		selectCollection(response.data.collection);
		notice.value = "API collection created.";
	} catch (failure) {
		if (!controller.signal.aborted)
			showError(
				failure?.response?.status === 409
					? "A collection already has that name or the project reached its limit."
					: "Unable to create the API collection.",
			);
	} finally {
		if (!controller.signal.aborted) saving.value = false;
	}
}

async function deleteRequest(request) {
	if (!selected.value || saving.value) return;
	await saveCollection(selected.value.requests.filter((item) => item.id !== request.id));
	if (!error.value) notice.value = "Request removed from the collection.";
}

async function deleteCollection() {
	if (!selected.value || !props.canWrite || saving.value || deleting.value) return;
	if (!window.confirm(t("Delete this API collection?"))) return;
	const id = selected.value.id;
	deleting.value = id;
	showError("");
	try {
		await axios.delete(`${endpoint()}/${encodeURIComponent(id)}`, { signal: controller.signal });
		collections.value = collections.value.filter((item) => item.id !== id);
		selectedID.value = "";
		if (collections.value.length) selectCollection(collections.value[0]);
		notice.value = "API collection deleted.";
	} catch {
		if (!controller.signal.aborted) showError("Unable to delete the API collection. Refresh and try again.");
	} finally {
		if (!controller.signal.aborted) deleting.value = "";
	}
}

function exportCollection() {
	if (!selected.value) return;
	const blob = new Blob([JSON.stringify({ name: selected.value.name, requests: selected.value.requests }, null, 2)], {
		type: "application/json",
	});
	const url = URL.createObjectURL(blob);
	const link = document.createElement("a");
	link.href = url;
	link.download = `${
		selected.value.name
			.toLowerCase()
			.replace(/[^a-z0-9]+/g, "-")
			.replace(/^-|-$/g, "") || "api-collection"
	}.json`;
	link.click();
	setTimeout(() => URL.revokeObjectURL(url), 0);
}

function removeSensitiveHeaders(request) {
	const isSensitive = (name) => {
		const lower = name?.trim().toLowerCase() || "";
		return (
			/auth|cookie|session|token|secret|credential|password|api[_-]?key/.test(lower) ||
			lower === "key" ||
			lower.endsWith("-key") ||
			lower.endsWith("_key")
		);
	};
	return { ...request, headers: (request.headers || []).filter((header) => !isSensitive(header.name)) };
}

async function importCollection(event) {
	const file = event.target.files?.[0];
	if (!file || saving.value || file.size > 1 << 20) {
		if (file) showError("Choose an API collection file that is 1 MiB or smaller.");
		return;
	}
	saving.value = true;
	showError("");
	notice.value = "";
	try {
		const imported = JSON.parse(await file.text());
		if (!imported || typeof imported.name !== "string" || !Array.isArray(imported.requests))
			throw new Error("Invalid collection.");
		const requests = imported.requests.map((request) => removeSensitiveHeaders(request));
		const response = await axios.post(endpoint(), { name: imported.name, requests }, { signal: controller.signal });
		collections.value.push(response.data.collection);
		selectCollection(response.data.collection);
		notice.value =
			"API collection imported. Authorization headers were removed; enter a token only when you run a request.";
	} catch (failure) {
		if (!controller.signal.aborted)
			showError(
				failure?.response?.status === 409
					? "A collection already has that name or the project reached its limit."
					: "Could not import this collection. Check its JSON structure and request fields.",
			);
	} finally {
		if (event.target) event.target.value = "";
		if (!controller.signal.aborted) saving.value = false;
	}
}

async function readResponse(response) {
	if (!response.body) return { body: "", truncated: false };
	const reader = response.body.getReader();
	const chunks = [];
	let size = 0;
	let truncated = false;
	while (true) {
		const { done, value } = await reader.read();
		if (done) break;
		const remaining = (1 << 20) - size;
		if (value.byteLength > remaining) {
			chunks.push(value.subarray(0, Math.max(0, remaining)));
			size = 1 << 20;
			truncated = true;
			await reader.cancel();
			break;
		}
		chunks.push(value);
		size += value.byteLength;
	}
	const bytes = new Uint8Array(size);
	let offset = 0;
	for (const chunk of chunks) {
		bytes.set(chunk, offset);
		offset += chunk.byteLength;
	}
	return { body: new TextDecoder().decode(bytes), truncated };
}

async function run(request) {
	if (running.value) return;
	showError("");
	notice.value = "";
	result.value = null;
	let target;
	try {
		const expanded = request.url.replaceAll("{{baseUrl}}", baseURL.value.trim().replace(/\/$/, ""));
		target = new URL(expanded);
		if (!new Set(["http:", "https:"]).has(target.protocol) || target.username || target.password || target.hash)
			throw new Error("unsupported target");
	} catch {
		showError("Set a valid HTTP or HTTPS base URL and check the request URL.");
		return;
	}
	let headers;
	try {
		headers = new Headers();
		for (const header of request.headers || []) headers.append(header.name, header.value);
		if (runtimeAuthorization.value) headers.set(runtimeCredentialHeader.value, runtimeAuthorization.value);
	} catch {
		showError("Check the request and credential header names and values.");
		return;
	}
	const options = {
		method: request.method,
		headers,
		credentials: "same-origin",
		redirect: "error",
		referrerPolicy: "no-referrer",
		signal: undefined,
	};
	if (request.method !== "GET" && request.method !== "HEAD" && request.body) options.body = request.body;
	running.value = request.id;
	runController = new AbortController();
	options.signal = runController.signal;
	const timeout = window.setTimeout(() => runController?.abort(), 15000);
	try {
		const response = await fetch(target, options);
		const responseBody = await readResponse(response);
		result.value = {
			status: response.status,
			statusText: response.statusText,
			body: responseBody.body,
			truncated: responseBody.truncated,
		};
	} catch {
		showError(
			runController.signal.aborted
				? "The request timed out or was cancelled."
				: "The request failed or the target blocked browser access. Check its CORS policy and try again.",
		);
	} finally {
		window.clearTimeout(timeout);
		runtimeAuthorization.value = "";
		running.value = "";
		runController = null;
	}
}

watch(
	() => props.projectId,
	() => {
		selectedID.value = "";
		collections.value = [];
		void load();
	},
);
onMounted(load);
onBeforeUnmount(() => {
	controller.abort();
	runController?.abort();
});
</script>

<template>
	<section class="devlab-inbox mt-3" aria-labelledby="api-collections-title">
		<div class="devlab-inbox-toolbar">
			<div>
				<h2 id="api-collections-title" class="mb-1 text-base font-semibold tracking-tight">
					{{ t("API collections") }}
				</h2>
				<p class="text-muted-foreground mb-0 text-sm text-pretty">
					{{ t("Save and share reusable API requests with this project.") }}
				</p>
			</div>
			<div class="flex flex-wrap gap-2">
				<Button
					v-if="canWrite"
					type="button"
					variant="outline"
					size="sm"
					:disabled="loading || saving"
					@click="fileInput?.click()"
				>
					{{ t("Import JSON") }}
				</Button>
				<Button
					v-if="canWrite"
					type="button"
					size="sm"
					:disabled="loading || saving"
					@click="
						creating = true;
						collectionName = '';
						error = '';
						notice = '';
					"
				>
					{{ t("New collection") }}
				</Button>
			</div>
		</div>
		<input ref="fileInput" class="sr-only" type="file" accept="application/json,.json" @change="importCollection" />
		<div
			v-if="error"
			class="mt-3 rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm"
			role="alert"
		>
			{{ t(error) }}
		</div>
		<div
			v-if="notice"
			class="mt-3 rounded-md border border-primary/40 bg-primary/10 px-3 py-2 text-sm"
			role="status"
		>
			{{ t(notice) }}
		</div>
		<div v-if="creating" class="mt-3 flex flex-wrap items-end gap-2">
			<div class="min-w-[12rem] flex-1 basis-64 space-y-1.5">
				<Label for="api-collection-name">{{ t("Collection name") }}</Label>
				<Input
					id="api-collection-name"
					v-model="collectionName"
					maxlength="100"
					@keyup.enter="createCollection"
				/>
			</div>
			<div class="flex gap-2 pb-0.5">
				<Button type="button" size="sm" :disabled="saving || !collectionName.trim()" @click="createCollection">
					{{ t("Create") }}
				</Button>
				<Button
					type="button"
					variant="link"
					size="sm"
					class="h-8 px-2"
					:disabled="saving"
					@click="creating = false"
				>
					{{ t("Cancel") }}
				</Button>
			</div>
		</div>
		<div v-if="loading" class="text-muted-foreground py-4 text-sm">{{ t("Loading API collections…") }}</div>
		<div v-else-if="!collections.length && !creating" class="devlab-workspace-empty mt-3">
			<Braces class="size-6" aria-hidden="true" />
			<h3>{{ t("No API collections yet") }}</h3>
			<p>
				{{
					t(
						"Create a collection or import a MIM DevLab JSON collection to reuse requests across environments.",
					)
				}}
			</p>
		</div>
		<div v-else-if="collections.length" class="mt-3 grid gap-4 lg:grid-cols-[minmax(0,14rem)_minmax(0,1fr)]">
			<aside class="space-y-1.5">
				<Label for="api-collection-select">{{ t("Project collections") }}</Label>
				<select
					id="api-collection-select"
					:class="selectClass"
					:value="selectedID"
					@change="selectCollection(collections.find((item) => item.id === $event.target.value))"
				>
					<option v-for="item in collections" :key="item.id" :value="item.id">{{ item.name }}</option>
				</select>
			</aside>
			<div v-if="selected" class="min-w-0 space-y-3">
				<div class="flex flex-wrap items-end justify-between gap-2">
					<div class="min-w-[12rem] flex-1 space-y-1.5">
						<Label for="api-collection-edit-name">{{ t("Collection name") }}</Label>
						<Input
							id="api-collection-edit-name"
							v-model="collectionName"
							maxlength="100"
							:disabled="!canWrite"
						/>
					</div>
					<div class="flex flex-wrap gap-2">
						<Button type="button" variant="outline" size="sm" @click="exportCollection">
							{{ t("Export JSON") }}
						</Button>
						<Button
							v-if="canWrite"
							type="button"
							size="sm"
							:disabled="saving || collectionName === selected.name"
							@click="saveCollection(selected.requests)"
						>
							{{ t("Save name") }}
						</Button>
						<Button
							v-if="canWrite"
							type="button"
							variant="outline"
							size="sm"
							class="border-destructive/40 text-destructive hover:bg-destructive/10"
							:disabled="saving || deleting"
							@click="deleteCollection"
						>
							{{ t("Delete") }}
						</Button>
					</div>
				</div>

				<div class="overflow-hidden rounded-md border border-border">
					<div class="flex items-center justify-between gap-2 border-b border-border px-3 py-2">
						<h3 class="mb-0 text-sm font-semibold">{{ t("Requests") }}</h3>
						<Button
							v-if="canWrite"
							type="button"
							variant="outline"
							size="sm"
							:disabled="saving"
							@click="editRequest()"
						>
							{{ t("Add request") }}
						</Button>
					</div>
					<p v-if="!selected.requests.length" class="text-muted-foreground mb-0 px-3 py-3 text-sm">
						{{ t("Add an HTTP request to start this collection.") }}
					</p>
					<div
						v-for="(request, index) in selected.requests"
						:key="request.id"
						class="flex flex-wrap items-center justify-between gap-2 px-3 py-2"
						:class="{'border-t border-border': index > 0 }"
					>
						<div class="min-w-0">
							<div class="flex flex-wrap items-center gap-2">
								<Badge variant="secondary" class="font-mono text-[0.65rem] font-normal uppercase">
									{{ request.method }}
								</Badge>
								<strong class="text-sm">{{ request.name }}</strong>
							</div>
							<div class="text-muted-foreground mt-0.5 break-all font-mono text-xs">
								{{ request.url }}
							</div>
						</div>
						<div class="flex flex-wrap gap-2">
							<Button type="button" size="sm" :disabled="!!running" @click="run(request)">
								{{ running === request.id ? t("Sending…") : t("Send") }}
							</Button>
							<Button
								v-if="canWrite"
								type="button"
								variant="outline"
								size="sm"
								:disabled="saving || !!running"
								@click="editRequest(request)"
							>
								{{ t("Edit") }}
							</Button>
							<Button
								v-if="canWrite"
								type="button"
								variant="outline"
								size="sm"
								class="border-destructive/40 text-destructive hover:bg-destructive/10"
								:disabled="saving || !!running"
								@click="deleteRequest(request)"
							>
								{{ t("Remove") }}
							</Button>
						</div>
					</div>
				</div>

				<form
					v-if="editingRequest"
					class="space-y-3 rounded-md border border-border p-3"
					@submit.prevent="saveRequest"
				>
					<h3 class="mb-0 text-sm font-semibold">{{ requestID ? t("Edit request") : t("New request") }}</h3>
					<div class="grid gap-3 md:grid-cols-12">
						<div class="space-y-1.5 md:col-span-3">
							<Label for="api-request-method">{{ t("Method") }}</Label>
							<select id="api-request-method" v-model="requestForm.method" :class="selectClass">
								<option>GET</option>
								<option>POST</option>
								<option>PUT</option>
								<option>PATCH</option>
								<option>DELETE</option>
								<option>HEAD</option>
								<option>OPTIONS</option>
							</select>
						</div>
						<div class="space-y-1.5 md:col-span-9">
							<Label for="api-request-name">{{ t("Request name") }}</Label>
							<Input id="api-request-name" v-model="requestForm.name" maxlength="100" required />
						</div>
						<div class="space-y-1.5 md:col-span-12">
							<Label for="api-request-url">{{ t("Request URL") }}</Label>
							<Input
								id="api-request-url"
								v-model="requestForm.url"
								class="font-mono"
								maxlength="2048"
								required
								placeholder="&#123;&#123;baseUrl&#125;&#125;/api/health"
							/>
							<p class="text-muted-foreground mb-0 mt-1 text-xs">
								{{ t("Use the shared base URL placeholder shown here:") }}
								<code>&#123;&#123;baseUrl&#125;&#125;</code>
							</p>
						</div>
						<div class="space-y-1.5 md:col-span-12">
							<Label for="api-request-headers">{{ t("Headers") }}</Label>
							<Textarea
								id="api-request-headers"
								v-model="requestForm.headersText"
								class="font-mono"
								rows="3"
								placeholder="Accept: application/json"
							/>
							<p class="text-muted-foreground mb-0 mt-1 text-xs">
								{{
									t(
										"Do not save authorization, cookies or API keys. Add authorization only when sending a request.",
									)
								}}
							</p>
						</div>
						<div class="space-y-1.5 md:col-span-12">
							<Label for="api-request-body">{{ t("Request body") }}</Label>
							<Textarea
								id="api-request-body"
								v-model="requestForm.body"
								class="font-mono"
								rows="5"
								maxlength="65536"
							/>
						</div>
					</div>
					<div class="flex justify-end gap-2">
						<Button type="button" variant="link" size="sm" class="h-8 px-2" @click="cancelRequest">
							{{ t("Cancel") }}
						</Button>
						<Button type="submit" size="sm" :disabled="saving || !canWrite">
							{{ t("Save request") }}
						</Button>
					</div>
				</form>

				<div class="space-y-2 rounded-md border border-border p-3">
					<h3 class="mb-0 text-sm font-semibold">{{ t("Run requests") }}</h3>
					<p class="text-muted-foreground text-sm text-pretty">
						{{
							t(
								"Requests run in this browser. External calls do not include DevLab session cookies, and redirects are blocked. The target must allow browser CORS access.",
							)
						}}
					</p>
					<div class="space-y-1.5">
						<Label for="api-run-base-url">{{ t("Environment base URL") }}</Label>
						<Input id="api-run-base-url" v-model="baseURL" class="font-mono" type="url" />
					</div>
					<div class="space-y-1.5">
						<Label for="api-run-credential-name">{{ t("Credential header name") }}</Label>
						<Input
							id="api-run-credential-name"
							v-model="runtimeCredentialHeader"
							class="font-mono"
							:disabled="!!running"
						/>
					</div>
					<div class="space-y-1.5">
						<Label for="api-run-authorization">{{ t("Credential value for this run (optional)") }}</Label>
						<Input
							id="api-run-authorization"
							v-model="runtimeAuthorization"
							class="font-mono"
							type="password"
							autocomplete="off"
							:disabled="!!running"
						/>
					</div>
					<div v-if="result" class="mt-2" aria-live="polite">
						<strong class="text-sm"
							>{{ t("Response") }}: {{ result.status }} {{ result.statusText }}</strong
						>
						<pre
							class="mt-2 mb-0 overflow-x-auto rounded-md border border-border bg-muted/40 p-2 font-mono text-xs text-wrap"
							>{{ result.body }}</pre
						>
						<p v-if="result.truncated" class="text-muted-foreground mb-0 mt-2 text-xs">
							{{ t("Response display is limited to 1 MiB.") }}
						</p>
					</div>
				</div>
			</div>
		</div>
	</section>
</template>
