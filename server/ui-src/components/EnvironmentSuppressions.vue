<script setup>
import { computed, onBeforeUnmount, ref } from "vue";
import axios from "axios";
import { useCommon } from "../composables/useCommon";
import { t } from "../stores/locale";

const props = defineProps({
	environment: { type: Object, required: true },
	canWrite: { type: Boolean, default: false },
});
const { resolve } = useCommon();
const controller = new AbortController();
const items = ref([]);
const email = ref("");
const query = ref("");
const loading = ref(false);
const loaded = ref(false);
const busy = ref(false);
const error = ref("");
const notice = ref("");
const endpoint = resolve(`/api/v1/environments/${encodeURIComponent(props.environment.id)}/email-suppressions`);
const filteredItems = computed(() => {
	const search = query.value.trim().toLocaleLowerCase();
	return search ? items.value.filter((item) => item.email.toLocaleLowerCase().includes(search)) : items.value;
});

async function load(successMessage = "") {
	if (loading.value) return;
	loading.value = true;
	error.value = "";
	try {
		const response = await axios.get(endpoint, {
			signal: controller.signal,
			headers: { "Cache-Control": "no-cache" },
		});
		if (controller.signal.aborted) return;
		if (!Array.isArray(response.data?.suppressions)) throw new Error("Invalid suppression list");
		items.value = response.data.suppressions;
		loaded.value = true;
		notice.value = successMessage;
	} catch {
		if (!controller.signal.aborted) {
			loaded.value = false;
			error.value = successMessage
				? "The change was saved, but the list could not be loaded. Reload the list."
				: "Unable to load suppressed recipients. Try again.";
		}
	} finally {
		if (!controller.signal.aborted) loading.value = false;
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
		if (remove) {
			await axios.delete(endpoint, { data: { email: value }, signal: controller.signal });
		} else {
			await axios.post(endpoint, { email: value }, { signal: controller.signal });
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
				error.value = "Could not confirm the change. Reload the list before trying again.";
			}
		}
	} finally {
		if (!controller.signal.aborted) busy.value = false;
	}
}

function open(event) {
	if (event.currentTarget.open && !loaded.value && !loading.value) load();
}

onBeforeUnmount(() => controller.abort());
</script>

<template>
	<details class="devlab-environment-settings mt-3" @toggle="open">
		<summary>{{ t("Suppressed recipients") }}</summary>
		<section class="card shadow-sm mt-3" :aria-label="t('Suppressed recipients')">
			<div class="card-body">
				<p class="small text-muted">
					{{
						t(
							"The list applies to supported /email, personalized JSON, multipart and MIME sends. A listed recipient rejects the entire personalized JSON, multipart or MIME request with HTTP 422; nothing is captured or queued.",
						)
					}}
				</p>
				<p class="small text-muted">
					{{
						t(
							"Scheduled sends are checked on submission; queued messages are not rechecked. Validation-only requests skip the list. Personalized JSON can explicitly bypass it; narrower bypass options cannot be enabled. SMTP and standalone sends are unaffected. This local simulation sends no real email.",
						)
					}}
				</p>
				<p v-if="loading" role="status">{{ t("Loading suppressed recipients…") }}</p>
				<p v-else-if="busy" role="status">{{ t("Saving changes…") }}</p>
				<p v-if="error" class="alert alert-danger small" role="alert">{{ t(error) }}</p>
				<p v-if="notice" class="alert alert-success small" role="status">{{ t(notice) }}</p>
				<button
					v-if="!loaded && !loading"
					type="button"
					class="btn btn-outline-secondary btn-sm"
					@click="load()"
				>
					{{ t("Reload list") }}
				</button>
				<template v-if="loaded">
					<form v-if="canWrite" class="row g-2 align-items-end mb-3" @submit.prevent="update(email)">
						<div class="col-12 col-md-8">
							<label for="suppression-email" class="form-label">{{ t("Email address") }}</label>
							<input
								id="suppression-email"
								v-model="email"
								class="form-control"
								type="text"
								inputmode="email"
								autocomplete="off"
								dir="ltr"
								:disabled="busy || loading"
								required
							/>
						</div>
						<div class="col-12 col-md-auto">
							<button class="btn btn-primary" :disabled="busy || loading || !email.trim()">
								{{ t("Add recipient") }}
							</button>
						</div>
					</form>
					<div class="mb-3">
						<label for="suppression-search" class="form-label">{{ t("Search recipients") }}</label>
						<input id="suppression-search" v-model="query" class="form-control" type="search" />
					</div>
					<p v-if="!items.length" class="text-muted mb-0">
						{{ t("No suppressed recipients in this environment.") }}
					</p>
					<p v-else-if="!filteredItems.length" class="text-muted mb-0">
						{{ t("No recipients match your search.") }}
					</p>
					<ul v-else class="list-group list-group-flush">
						<li
							v-for="item in filteredItems"
							:key="item.email"
							class="list-group-item d-flex flex-wrap align-items-center justify-content-between gap-2 px-0"
						>
							<bdi dir="ltr" class="text-break">{{ item.email }}</bdi>
							<button
								v-if="canWrite"
								type="button"
								class="btn btn-sm btn-outline-danger"
								:disabled="busy || loading"
								:aria-label="t('Remove {email}', { email: item.email })"
								@click="update(item.email, true)"
							>
								{{ t("Remove") }}
							</button>
						</li>
					</ul>
				</template>
			</div>
		</section>
	</details>
</template>
