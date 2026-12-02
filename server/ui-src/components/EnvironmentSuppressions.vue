<script setup>
import { computed, onBeforeUnmount, ref, watch } from "vue";
import axios from "axios";
import { ChevronDown, CircleSlash } from "lucide-vue-next";
import { useCommon } from "../composables/useCommon";
import { t } from "../stores/locale";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";

const props = defineProps({
	environment: { type: Object, required: true },
	canWrite: { type: Boolean, default: false },
	streams: { type: Array, required: true },
});
const { resolve } = useCommon();
const controller = new AbortController();
let listController;
const selectedStream = ref("outbound");
const expanded = ref(false);
const items = ref([]);
const email = ref("");
const query = ref("");
const loading = ref(false);
const loaded = ref(false);
const busy = ref(false);
const uncertain = ref(false);
const error = ref("");
const notice = ref("");
const endpoint = resolve(`/api/v1/environments/${encodeURIComponent(props.environment.id)}/email-suppressions`);
const filteredItems = computed(() => {
	const search = query.value.trim().toLocaleLowerCase();
	return search ? items.value.filter((item) => item.email.toLocaleLowerCase().includes(search)) : items.value;
});

async function load(successMessage = "") {
	listController?.abort();
	const request = new AbortController();
	listController = request;
	loading.value = true;
	error.value = "";
	try {
		const response = await axios.get(endpoint, {
			signal: request.signal,
			params: selectedStream.value === "outbound" ? {} : { stream: selectedStream.value },
			headers: { "Cache-Control": "no-cache" },
		});
		if (request.signal.aborted) return;
		if (!Array.isArray(response.data?.suppressions)) throw new Error("Invalid suppression list");
		items.value = response.data.suppressions;
		loaded.value = true;
		if (uncertain.value && !successMessage)
			successMessage = "The recipient list was reloaded. Review it before trying again.";
		uncertain.value = false;
		notice.value = successMessage;
	} catch {
		if (!request.signal.aborted) {
			loaded.value = false;
			error.value = successMessage
				? "The change was saved, but the list could not be loaded. Reload the list."
				: "Unable to load suppressed recipients. Try again.";
		}
	} finally {
		if (listController === request) loading.value = false;
	}
}

async function update(address, remove = false) {
	if (!props.canWrite || busy.value || loading.value || !loaded.value) return;
	const value = address.trim();
	if (!value) return;
	busy.value = true;
	error.value = "";
	notice.value = "";
	try {
		const params = selectedStream.value === "outbound" ? {} : { stream: selectedStream.value };
		if (remove) {
			await axios.delete(endpoint, { data: { email: value }, params, signal: controller.signal });
		} else {
			await axios.post(endpoint, { email: value }, { params, signal: controller.signal });
			email.value = "";
		}
		if (!controller.signal.aborted)
			await load(remove ? "Recipient removed from the list." : "Recipient added to the list.");
	} catch (failure) {
		if (!controller.signal.aborted) {
			if (failure.response?.status === 400) {
				error.value = "Check the email address and try again.";
			} else {
				loaded.value = false;
				uncertain.value = true;
				error.value = "Could not confirm the change. Reload the list before trying again.";
			}
		}
	} finally {
		if (!controller.signal.aborted) busy.value = false;
	}
}

function open(event) {
	expanded.value = event.currentTarget.open;
	if (expanded.value && !loaded.value && !loading.value) load();
}

defineExpose({ hasPendingWrite: () => busy.value, hasUnconfirmedWrite: () => uncertain.value });

watch(selectedStream, () => {
	listController?.abort();
	items.value = [];
	loaded.value = false;
	email.value = "";
	query.value = "";
	error.value = "";
	notice.value = "";
	if (expanded.value) load();
});
watch(
	() => props.streams,
	(streams) => {
		if (!streams.some((stream) => stream.id === selectedStream.value)) selectedStream.value = "outbound";
	},
);

onBeforeUnmount(() => {
	listController?.abort();
	controller.abort();
});
</script>

<template>
	<details class="group mt-3 rounded-lg border border-border bg-card" @toggle="open">
		<summary
			class="flex cursor-pointer list-none items-center justify-between gap-2 px-4 py-3 text-sm font-medium [&::-webkit-details-marker]:hidden"
		>
			{{ t("Suppressed recipients") }}
			<ChevronDown
				class="size-4 shrink-0 text-muted-foreground transition-transform duration-200 group-open:rotate-180 motion-reduce:transition-none"
				aria-hidden="true"
			/>
		</summary>
		<section class="grid gap-4 border-t border-border p-4" :aria-label="t('Suppressed recipients')">
			<div class="grid gap-1.5">
				<Label for="suppression-stream">{{ t("Email stream") }}</Label>
				<select
					id="suppression-stream"
					v-model="selectedStream"
					class="flex h-8 w-full rounded-md border border-input bg-transparent px-3 py-1 text-sm shadow-xs outline-none transition-[color,box-shadow,border-color] duration-150 ease-out focus-visible:border-ring focus-visible:ring-2 focus-visible:ring-ring/40 disabled:cursor-not-allowed disabled:opacity-50"
					:disabled="busy || uncertain"
				>
					<option v-for="stream in streams" :key="stream.id" :value="stream.id">
						{{ stream.name }} ({{ stream.id }}){{ stream.archived ? ` — ${t("Archived")}` : "" }}
					</option>
				</select>
			</div>
			<div class="grid gap-1.5 text-sm text-muted-foreground">
				<p>
					{{
						t(
							"Each stream has its own recipient list. SMTP uses the default stream; supported email APIs can select a named stream. Sends to archived streams are rejected.",
						)
					}}
				</p>
				<p>
					{{
						t(
							"A listed recipient rejects the whole SMTP transaction after DATA; API responses vary by endpoint.",
						)
					}}
				</p>
				<p>
					{{
						t(
							"Scheduled sends are checked at submission. Queued messages, validation-only requests and standalone sends are unaffected. Supported clients can explicitly bypass the list. This local simulation may differ from real services.",
						)
					}}
				</p>
			</div>
			<p v-if="loading" class="text-sm text-muted-foreground" role="status">
				{{ t("Loading suppressed recipients…") }}
			</p>
			<p v-else-if="busy" class="text-sm text-muted-foreground" role="status">{{ t("Saving changes…") }}</p>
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
			<div v-if="!loaded && !loading">
				<Button type="button" variant="outline" size="sm" @click="load()">
					{{ t("Reload list") }}
				</Button>
			</div>
			<template v-if="loaded">
				<form
					v-if="canWrite"
					class="grid gap-4 rounded-lg border border-border bg-muted/30 p-4 sm:grid-cols-[minmax(0,1fr)_auto] sm:items-end"
					@submit.prevent="update(email)"
				>
					<div class="grid gap-1.5">
						<Label for="suppression-email">{{ t("Email address") }}</Label>
						<Input
							id="suppression-email"
							v-model="email"
							type="text"
							inputmode="email"
							autocomplete="off"
							dir="ltr"
							:disabled="busy || loading"
							required
						/>
					</div>
					<Button type="submit" size="sm" :disabled="busy || loading || !email.trim()">
						{{ t("Add recipient") }}
					</Button>
				</form>
				<div class="grid gap-1.5">
					<Label for="suppression-search">{{ t("Search recipients") }}</Label>
					<Input id="suppression-search" v-model="query" type="search" />
				</div>
				<div
					v-if="!items.length"
					class="flex flex-col items-center gap-2 rounded-lg border border-dashed border-border p-8 text-center"
				>
					<span class="grid size-10 place-items-center rounded-lg bg-primary/10 text-primary">
						<CircleSlash class="size-5" aria-hidden="true" />
					</span>
					<p class="text-sm text-muted-foreground">
						{{ t("No suppressed recipients in this stream.") }}
					</p>
				</div>
				<p v-else-if="!filteredItems.length" class="text-sm text-muted-foreground">
					{{ t("No recipients match your search.") }}
				</p>
				<ul v-else class="divide-y divide-border rounded-lg border border-border">
					<li
						v-for="item in filteredItems"
						:key="item.email"
						class="flex items-center gap-3 px-3 py-2.5 text-sm transition-colors hover:bg-muted/50"
					>
						<bdi dir="ltr" class="min-w-0 flex-1 break-words font-mono text-xs">{{ item.email }}</bdi>
						<Button
							v-if="canWrite"
							type="button"
							variant="ghost"
							size="xs"
							class="text-destructive hover:text-destructive"
							:disabled="busy || loading"
							:aria-label="t('Remove {email}', { email: item.email })"
							@click="update(item.email, true)"
						>
							{{ t("Remove") }}
						</Button>
					</li>
				</ul>
			</template>
		</section>
	</details>
</template>
