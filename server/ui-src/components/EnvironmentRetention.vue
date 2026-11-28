<script setup>
import { ref, watch } from "vue";
import axios from "axios";
import { useCommon } from "../composables/useCommon";
import { t } from "../stores/locale";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";

const props = defineProps({ environment: { type: Object, required: true } });
const { resolve } = useCommon();
const hours = ref("");
const busy = ref(false);
const loading = ref(false);
const loaded = ref(false);
const recovery = ref("");
const message = ref("");
const error = ref("");
let environmentVersion = 0;
let requestVersion = 0;

function path() {
	return resolve(`/api/v1/environments/${encodeURIComponent(props.environment.id)}/retention`);
}

function current(environmentID, version) {
	return props.environment.id === environmentID && environmentVersion === version;
}

async function load() {
	const environmentID = props.environment.id;
	const environment = environmentVersion;
	const request = ++requestVersion;
	loading.value = true;
	try {
		const response = await axios.get(path(), { headers: { "Cache-Control": "no-cache" } });
		if (!current(environmentID, environment) || request !== requestVersion) return;
		const seconds = response.data?.max_age_seconds;
		if (!Number.isInteger(seconds) || (seconds !== 0 && (seconds < 3600 || seconds > 31536000))) {
			throw new Error("Invalid retention settings");
		}
		hours.value = seconds / 3600;
		loaded.value = true;
		if (recovery.value === "uncertain") {
			error.value =
				"Could not confirm whether cleanup was saved. The current setting is shown. Review it before saving again.";
		} else if (recovery.value === "switched") {
			error.value =
				"A save was pending while you switched environments. The current setting is shown. Review it before saving again.";
		} else {
			error.value = "";
		}
		recovery.value = "";
	} catch {
		if (!current(environmentID, environment) || request !== requestVersion) return;
		loaded.value = false;
		error.value = recovery.value
			? "Could not confirm the current cleanup setting. Reload it before saving again."
			: "Unable to load cleanup settings.";
	} finally {
		if (request === requestVersion) loading.value = false;
	}
}

async function refreshAfterSwitch(environmentID) {
	if (props.environment.id !== environmentID) return;
	loaded.value = false;
	recovery.value = "switched";
	await load();
}

async function save() {
	if (busy.value || loading.value || !loaded.value) return;
	const value = Number(hours.value);
	if (String(hours.value).trim() === "" || !Number.isFinite(value) || (value !== 0 && (value < 1 || value > 8760))) {
		error.value = "Enter 0 to disable or an age from 1 to 8,760 hours.";
		message.value = "";
		return;
	}
	const environmentID = props.environment.id;
	const environment = environmentVersion;
	busy.value = true;
	message.value = "";
	error.value = "";
	try {
		let response;
		try {
			response = await axios.put(path(), { max_age_seconds: Math.round(value * 3600) });
		} catch (cause) {
			if (!current(environmentID, environment)) {
				await refreshAfterSwitch(environmentID);
				return;
			}
			const status = cause.response?.status;
			if (status >= 400 && status < 500 && status !== 408 && status !== 429) {
				error.value =
					status === 400 || status === 422
						? "Enter 0 to disable or an age from 1 to 8,760 hours."
						: "Unable to save cleanup settings. Check your access and try again.";
				return;
			}
			loaded.value = false;
			recovery.value = "uncertain";
			await load();
			return;
		}
		if (!current(environmentID, environment)) {
			await refreshAfterSwitch(environmentID);
			return;
		}
		if (response.status !== 204) {
			loaded.value = false;
			recovery.value = "uncertain";
			await load();
			return;
		}
		message.value = "Cleanup settings saved.";
	} finally {
		busy.value = false;
	}
}

watch(
	() => props.environment.id,
	() => {
		environmentVersion++;
		hours.value = "";
		loaded.value = false;
		recovery.value = "";
		message.value = "";
		error.value = "";
		load();
	},
	{ immediate: true },
);
</script>

<template>
	<section
		class="mt-4 rounded-lg border border-border bg-card shadow-xs"
		data-settings-panel="retention"
		aria-labelledby="retention-title"
	>
		<div class="grid gap-4 p-4">
			<div class="grid gap-1">
				<h2 id="retention-title" class="text-sm font-semibold tracking-tight">{{ t("Automatic cleanup") }}</h2>
				<p class="text-sm text-muted-foreground">
					{{
						t(
							"Set 0 to disable cleanup, or choose an age from 1 hour to 365 days. Older email, SMS, and webhooks in this environment may be deleted within a minute.",
						)
					}}
				</p>
			</div>
			<form class="flex flex-wrap items-end gap-3" @submit.prevent="save">
				<div class="grid gap-1.5">
					<Label for="retention-hours">{{ t("Keep records for (hours)") }}</Label>
					<Input
						id="retention-hours"
						v-model="hours"
						type="number"
						min="0"
						max="8760"
						step="any"
						:disabled="busy || loading || !loaded"
						required
					/>
				</div>
				<Button type="submit" variant="outline" size="sm" :disabled="busy || loading || !loaded">
					{{ t("Save retention") }}
				</Button>
			</form>
			<p v-if="message" class="rounded-md border border-border bg-muted/50 px-3 py-2 text-sm" role="status">
				{{ t(message) }}
			</p>
			<p
				v-if="error"
				class="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm"
				role="alert"
			>
				{{ t(error) }}
			</p>
			<div v-if="!loaded && !loading">
				<Button variant="outline" size="sm" :disabled="busy" @click="load">
					{{ t("Reload cleanup settings") }}
				</Button>
			</div>
		</div>
	</section>
</template>
