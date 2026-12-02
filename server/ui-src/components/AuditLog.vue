<script setup>
import { ref } from "vue";
import axios from "axios";
import { ChevronDown, ScrollText } from "lucide-vue-next";
import { useCommon } from "../composables/useCommon";
import { t } from "../stores/locale";
import { Button } from "@/components/ui/button";

const { resolve } = useCommon();
const events = ref([]);
const error = ref("");
const busy = ref(false);

const actionLabels = {
	"session.login": "Signed in",
	"session.logout": "Signed out",
	"groups.post": "Created a group",
	"group.delete": "Deleted a group",
	"group.members.post": "Added a group member",
	"group.members.delete": "Removed a group member",
	"group.projects.post": "Created a project",
	"local_users.post": "Created a local user",
	"local_user.delete": "Disabled a local user",
	"local_user_password.post": "Reset a local user password",
	"local_password.post": "Changed local password",
	"project.members.post": "Added a project member",
	"project.members.delete": "Removed a project member",
	"project.environments.post": "Created an environment",
	"environment.tokens.post": "Issued a service credential",
	"environment.token.delete": "Revoked a service credential",
	"ai.providers.put": "Updated AI provider settings",
};

const statusLabels = {
	200: "Succeeded (200)",
	201: "Created (201)",
	204: "No content (204)",
	400: "Bad request (400)",
	401: "Unauthorized (401)",
	403: "Forbidden (403)",
	404: "Not found (404)",
	409: "Conflict (409)",
	422: "Unprocessable (422)",
	429: "Too many requests (429)",
	500: "Server error (500)",
	503: "Unavailable (503)",
};

function knownAction(action) {
	return Object.prototype.hasOwnProperty.call(actionLabels, action);
}

function knownStatus(status) {
	return Object.prototype.hasOwnProperty.call(statusLabels, status);
}

function formatAction(action) {
	return t(actionLabels[action] || action);
}

function formatStatus(status) {
	return t(statusLabels[status] || String(status));
}

async function load() {
	busy.value = true;
	error.value = "";
	try {
		const response = await axios.get(resolve("/api/v1/audit"), { params: { limit: 50 } });
		events.value = response.data.events;
	} catch {
		error.value = "Unable to load the audit log.";
	} finally {
		busy.value = false;
	}
}

function toggle(event) {
	if (event.target.open) load();
}
</script>

<template>
	<section
		class="mt-3 max-w-4xl"
		data-settings-panel="audit"
		data-settings-locale="body-localized"
		aria-labelledby="settings-audit-title"
	>
		<details class="group rounded-lg border border-border bg-card" @toggle="toggle">
			<summary
				id="settings-audit-title"
				class="flex cursor-pointer list-none items-center justify-between gap-2 rounded-lg px-4 py-3 text-sm font-medium outline-none transition-[box-shadow] duration-150 ease-out focus-visible:ring-2 focus-visible:ring-ring motion-reduce:transition-none [&::-webkit-details-marker]:hidden"
			>
				{{ t("Recent audit events") }}
				<ChevronDown
					class="size-4 shrink-0 text-muted-foreground transition-transform duration-200 group-open:rotate-180 motion-reduce:transition-none"
					aria-hidden="true"
				/>
			</summary>
			<div class="grid gap-3 border-t border-border px-4 py-3">
				<div class="grid gap-1.5">
					<p class="text-sm text-muted-foreground">
						{{ t("Recent sign-ins, sign-outs, and management actions across this instance.") }}
					</p>
					<p class="text-xs text-muted-foreground" data-settings-locale="body-localized">
						{{
							t(
								"Advanced tool bodies are localized. Spam or HTML-check finding text from analysis services may remain English.",
							)
						}}
					</p>
					<p class="text-xs text-muted-foreground" data-settings-locale="en-pending">
						{{
							t(
								"Residual English: analysis-service spam rule catalog Name/Description, and caniemail HTML-check dataset finding text.",
							)
						}}
					</p>
				</div>
				<div
					v-if="error"
					class="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm"
					role="alert"
				>
					{{ t(error) }}
				</div>
				<div class="flex justify-end">
					<Button variant="outline" size="sm" :disabled="busy" @click="load">
						{{ t("Refresh audit log") }}
					</Button>
				</div>
				<div
					v-if="!busy && !events.length"
					class="flex items-center gap-3 rounded-lg border border-dashed border-border px-4 py-6"
				>
					<span class="grid size-10 shrink-0 place-items-center rounded-lg bg-primary/10 text-primary">
						<ScrollText class="size-5" aria-hidden="true" />
					</span>
					<p class="text-sm text-muted-foreground">{{ t("No events found.") }}</p>
				</div>
				<div
					v-else
					class="overflow-x-auto rounded-lg border border-border"
					data-audit-table
					data-settings-locale="body-localized"
				>
					<table class="w-full text-sm">
						<thead>
							<tr>
								<th
									scope="col"
									class="h-9 bg-muted/40 px-3 text-start text-xs font-medium text-muted-foreground"
								>
									{{ t("Time") }}
								</th>
								<th
									scope="col"
									class="h-9 bg-muted/40 px-3 text-start text-xs font-medium text-muted-foreground"
								>
									{{ t("Actor") }}
								</th>
								<th
									scope="col"
									class="h-9 bg-muted/40 px-3 text-start text-xs font-medium text-muted-foreground"
								>
									{{ t("Action") }}
								</th>
								<th
									scope="col"
									class="h-9 bg-muted/40 px-3 text-start text-xs font-medium text-muted-foreground"
								>
									{{ t("Status") }}
								</th>
							</tr>
						</thead>
						<tbody>
							<tr v-for="event in events" :key="event.id" class="hover:bg-muted/50">
								<td class="whitespace-nowrap border-t border-border px-3 py-2 align-middle">
									{{ new Date(event.created_at).toLocaleString() }}
								</td>
								<td class="break-words border-t border-border px-3 py-2 align-middle">
									{{ event.subject || event.service_token_id || t("Unknown") }}
								</td>
								<td class="break-words border-t border-border px-3 py-2 align-middle">
									<span
										v-if="knownAction(event.action)"
										data-audit-code="owned-action"
										data-settings-locale="body-localized"
										:title="event.action"
										>{{ formatAction(event.action) }}</span
									>
									<bdi
										v-else
										class="font-mono text-xs"
										dir="ltr"
										lang="en"
										translate="no"
										data-audit-code="raw-action"
										data-settings-locale="en-pending"
										>{{ event.action }}</bdi
									>
								</td>
								<td class="border-t border-border px-3 py-2 align-middle">
									<span
										v-if="knownStatus(event.status)"
										data-audit-code="owned-status"
										data-settings-locale="body-localized"
										:title="String(event.status)"
										>{{ formatStatus(event.status) }}</span
									>
									<bdi
										v-else
										class="font-mono text-xs"
										dir="ltr"
										lang="en"
										translate="no"
										data-audit-code="raw-status"
										data-settings-locale="en-pending"
										>{{ event.status }}</bdi
									>
								</td>
							</tr>
						</tbody>
					</table>
				</div>
			</div>
		</details>
	</section>
</template>
