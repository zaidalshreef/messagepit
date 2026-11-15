<script setup>
import { computed, onBeforeUnmount, ref, watch } from "vue";
import axios from "axios";
import { onBeforeRouteLeave } from "vue-router";
import { useCommon } from "../composables/useCommon";
import { locale, t } from "../stores/locale";
import { signedOut, signOutPending, signOutUnknown, suppressSignOutUnload } from "../stores/session";

const props = defineProps({ environment: { type: Object, required: true }, scopePending: Boolean });
const { resolve } = useCommon();
const tokens = ref([]);
const name = ref("");
const role = ref("developer");
const minutes = ref(60);
const secret = ref("");
const issuedID = ref("");
const earlierSecret = ref(false);
const error = ref("");
const notice = ref("");
const busy = ref(false);
const issuing = ref(false);
const credentialSection = ref(null);
const loading = ref(false);
const loaded = ref(false);
const recovery = ref(null);
const requestTimeout = 10000;
const locked = computed(
	() =>
		busy.value ||
		signOutPending.value ||
		signedOut.value ||
		signOutUnknown.value ||
		props.scopePending ||
		loading.value ||
		!loaded.value ||
		!!recovery.value,
);
let requestVersion = 0;
let environmentVersion = 0;

function path(suffix = "") {
	return resolve(`/api/v1/environments/${encodeURIComponent(props.environment.id)}/tokens${suffix}`);
}

function current(environmentID, version) {
	return environmentID === props.environment.id && version === environmentVersion;
}

function confirmedRejection(error) {
	const status = error.response?.status;
	return status >= 400 && status < 500 && status !== 408 && status !== 429;
}

async function load() {
	const environmentID = props.environment.id;
	const environment = environmentVersion;
	const version = ++requestVersion;
	loading.value = true;
	try {
		const response = await axios.get(path(), { timeout: requestTimeout });
		if (!current(environmentID, environment) || version !== requestVersion) return null;
		if (!Array.isArray(response.data?.tokens)) throw new Error("Invalid credential list");
		tokens.value = response.data.tokens;
		loaded.value = true;
		return true;
	} catch {
		if (!current(environmentID, environment) || version !== requestVersion) return null;
		loaded.value = false;
		return false;
	} finally {
		if (version === requestVersion) loading.value = false;
	}
}

async function refreshCredentials() {
	const result = await load();
	if (result === null) return;
	if (!result) {
		error.value =
			{
				"issue-unknown":
					"Could not confirm whether the credential was issued. Its one-time secret cannot be recovered. Reload the list and revoke any unwanted credential before issuing another.",
				"issue-saved":
					"Credential issued, but the list could not be refreshed. Copy it now, then reload the list.",
				"revoke-unknown":
					"Could not confirm whether the credential was revoked. Reload the list before retrying.",
				"revoke-saved": "Credential revoked, but the list could not be refreshed. Reload the list.",
			}[recovery.value?.kind] || "Unable to load credentials.";
		return;
	}
	error.value = "";
	if (recovery.value?.kind === "issue-unknown") {
		error.value =
			"Could not confirm whether the credential was issued. Its one-time secret cannot be recovered. Review the refreshed list and revoke any unwanted credential before issuing another.";
	} else if (recovery.value?.kind === "revoke-unknown") {
		if (tokens.value.find((token) => token.id === recovery.value.tokenID)?.revoked) {
			if (issuedID.value === recovery.value.tokenID) secret.value = "";
			notice.value = "Credential is revoked.";
		} else {
			error.value =
				"Could not confirm whether the credential was revoked. Review the refreshed list before retrying.";
		}
	} else if (recovery.value?.kind === "revoke-saved") {
		notice.value = "Credential is revoked.";
	}
	recovery.value = null;
}

function finishIssuance() {
	issuing.value = false;
	if (notice.value === "Wait for credential issuance to finish before leaving.") notice.value = "";
}

async function issue() {
	if (!name.value.trim() || locked.value) return;
	if (secret.value && !window.confirm(t("Issuing another credential will replace the displayed secret. Continue?")))
		return;
	busy.value = true;
	issuing.value = true;
	error.value = "";
	notice.value = "";
	const environmentID = props.environment.id;
	const environment = environmentVersion;
	try {
		let response;
		try {
			response = await axios.post(
				path(),
				{
					name: name.value.trim(),
					role: role.value,
					ttl_seconds: Number(minutes.value) * 60,
				},
				{ timeout: requestTimeout },
			);
		} catch (cause) {
			if (!current(environmentID, environment)) return;
			if (confirmedRejection(cause)) {
				error.value = "Unable to issue the credential. Check the name and lifetime.";
				return;
			}
			name.value = "";
			earlierSecret.value = !!secret.value;
			recovery.value = { kind: "issue-unknown" };
			finishIssuance();
			await refreshCredentials();
			return;
		}
		if (!current(environmentID, environment)) return;
		if (
			typeof response.data?.secret !== "string" ||
			!response.data.secret ||
			typeof response.data?.token?.id !== "string" ||
			!response.data.token.id
		) {
			name.value = "";
			earlierSecret.value = !!secret.value;
			recovery.value = { kind: "issue-unknown" };
			finishIssuance();
			await refreshCredentials();
			return;
		}
		secret.value = response.data.secret;
		issuedID.value = response.data.token.id;
		earlierSecret.value = false;
		name.value = "";
		recovery.value = { kind: "issue-saved" };
		finishIssuance();
		await refreshCredentials();
	} finally {
		busy.value = false;
		finishIssuance();
	}
}

async function revoke(token) {
	if (locked.value || !window.confirm(t("Revoke the credential “{name}”?", { name: `\u2068${token.name}\u2069` })))
		return;
	busy.value = true;
	error.value = "";
	notice.value = "";
	const environmentID = props.environment.id;
	const environment = environmentVersion;
	try {
		try {
			await axios.delete(path(`/${encodeURIComponent(token.id)}`));
		} catch (cause) {
			if (!current(environmentID, environment)) return;
			if (confirmedRejection(cause)) {
				error.value = "Unable to revoke the credential.";
				return;
			}
			recovery.value = { kind: "revoke-unknown", tokenID: token.id };
			await refreshCredentials();
			return;
		}
		if (!current(environmentID, environment)) return;
		if (issuedID.value === token.id) secret.value = "";
		recovery.value = { kind: "revoke-saved", tokenID: token.id };
		await refreshCredentials();
	} finally {
		busy.value = false;
	}
}

function expiry(value) {
	const date = new Date(value);
	if (Number.isNaN(date.getTime())) return t("Expiration unavailable");
	return new Intl.DateTimeFormat(locale.value === "ar" ? "ar-SA-u-ca-gregory" : "en", {
		dateStyle: "medium",
		timeStyle: "short",
	}).format(date);
}

function confirmScopeChange() {
	if (issuing.value || signOutPending.value) {
		credentialSection.value?.closest("details")?.setAttribute("open", "");
		notice.value = signOutPending.value
			? "Wait for sign-out to finish before leaving."
			: "Wait for credential issuance to finish before leaving.";
		return false;
	}
	if (recovery.value?.kind === "issue-unknown")
		return window.confirm(
			t(
				"Credential issuance could not be confirmed. Leave before reviewing the list and saving any displayed secret?",
			),
		);
	if (!secret.value || window.confirm(t("This action may clear the displayed credential. Continue?"))) return true;
	credentialSection.value?.closest("details")?.setAttribute("open", "");
	return false;
}

function protectCredential(event) {
	if (
		(!issuing.value && !signOutPending.value && !secret.value && recovery.value?.kind !== "issue-unknown") ||
		suppressSignOutUnload(event)
	)
		return;
	event.preventDefault();
	event.returnValue = "";
}

function beforeSignOut(event) {
	if (!event.defaultPrevented && !confirmScopeChange()) event.preventDefault();
}

defineExpose({ confirmScopeChange });
onBeforeRouteLeave(confirmScopeChange);
window.addEventListener("beforeunload", protectCredential);
window.addEventListener("devlab-before-sign-out", beforeSignOut);
onBeforeUnmount(() => {
	environmentVersion++;
	window.removeEventListener("beforeunload", protectCredential);
	window.removeEventListener("devlab-before-sign-out", beforeSignOut);
});
watch(signOutPending, (pending) => {
	if (!pending && notice.value === "Wait for sign-out to finish before leaving.") notice.value = "";
});

watch(
	() => props.environment.id,
	() => {
		environmentVersion++;
		secret.value = "";
		issuedID.value = "";
		earlierSecret.value = false;
		error.value = "";
		notice.value = "";
		loaded.value = false;
		recovery.value = null;
		tokens.value = [];
		refreshCredentials();
	},
	{ immediate: true },
);
</script>

<template>
	<section ref="credentialSection" class="card shadow-sm mt-4" aria-labelledby="credentials-title">
		<div class="card-body">
			<h2 id="credentials-title" class="h5">{{ t("Service credentials") }}</h2>
			<p class="text-muted small">
				{{ t("Credentials are limited to this environment and can last up to one year.") }}
			</p>
			<div v-if="error" class="alert alert-danger" role="alert">{{ t(error) }}</div>
			<div v-if="notice" class="alert alert-success" role="status">{{ t(notice) }}</div>
			<button
				v-if="!loaded && !loading"
				class="btn btn-outline-secondary mb-3"
				:disabled="busy || loading"
				@click="refreshCredentials"
			>
				{{ t("Reload credentials") }}
			</button>
			<form class="row g-2 align-items-end mb-3" @submit.prevent="issue">
				<div class="col-md-4">
					<label for="token-name" class="form-label">{{ t("Credential name") }}</label
					><input
						id="token-name"
						v-model="name"
						class="form-control"
						maxlength="100"
						dir="auto"
						autocomplete="off"
						required
					/>
				</div>
				<div class="col-md-3">
					<label for="token-role" class="form-label">{{ t("Role") }}</label
					><select id="token-role" v-model="role" class="form-select">
						<option value="developer">{{ t("Developer") }}</option>
						<option value="viewer">{{ t("Viewer") }}</option>
					</select>
				</div>
				<div class="col-md-3">
					<label for="token-minutes" class="form-label">{{ t("Lifetime (minutes)") }}</label
					><input
						id="token-minutes"
						v-model="minutes"
						class="form-control"
						type="number"
						min="1"
						max="525600"
						required
					/>
				</div>
				<div class="col-md-2">
					<button class="btn btn-primary w-100" :disabled="locked">{{ t("Issue credential") }}</button>
				</div>
			</form>
			<div v-if="secret" class="alert alert-warning" role="status">
				<strong>{{ t("Copy this credential now.") }}</strong> {{ t("It will not be shown again.") }}
				<span v-if="earlierSecret">{{ t("The credential below was issued earlier.") }}</span>
				<label for="token-secret" class="visually-hidden">{{ t("New service credential") }}</label>
				<textarea
					id="token-secret"
					:value="secret"
					class="form-control font-monospace mt-2"
					rows="2"
					dir="ltr"
					spellcheck="false"
					readonly
					@focus="$event.target.select()"
				></textarea>
				<p class="small mt-2 mb-0">
					{{ t("SMTP username:") }}
					<code
						><bdi dir="ltr">mpt_{{ issuedID }}</bdi></code
					>.
					{{ t("Use this credential as the password.") }}
					{{ t("If your client requires the same value for both fields, use the full credential for each.") }}
				</p>
			</div>
			<p v-if="loaded && !tokens.length" class="text-muted mb-0">
				{{ t("No credentials for this environment.") }}
			</p>
			<ul v-else class="list-group list-group-flush">
				<li
					v-for="token in tokens"
					:key="token.id"
					class="list-group-item d-flex flex-wrap justify-content-between align-items-center gap-2 px-0"
				>
					<span class="text-break">
						<strong
							><bdi dir="auto">{{ token.name }}</bdi></strong
						>
						<span class="small text-muted">
							· {{ t({ viewer: "Viewer", developer: "Developer" }[token.role] || token.role) }} ·
							{{ t("Expires") }} <bdi dir="auto">{{ expiry(token.expires_at) }}</bdi>
							<template v-if="token.revoked"> · {{ t("Revoked") }}</template>
						</span>
					</span>
					<button
						v-if="!token.revoked"
						class="btn btn-sm btn-outline-danger"
						:disabled="locked"
						:aria-label="t('Revoke credential {name}', { name: token.name })"
						@click="revoke(token)"
					>
						{{ t("Revoke") }}
					</button>
				</li>
			</ul>
		</div>
	</section>
</template>
