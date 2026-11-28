<script setup>
import { onMounted, ref } from "vue";
import axios from "axios";
import { useCommon } from "../composables/useCommon";
import { t } from "../stores/locale";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";

const { resolve } = useCommon();
const loading = ref(true);
const error = ref("");
const notice = ref("");
const identities = ref([]);
const providers = ref([]);
const hasPassword = ref(true);
const newPassword = ref("");
const busy = ref(false);

const load = async () => {
	loading.value = true;
	error.value = "";
	try {
		const { data } = await axios.get(resolve("/api/v1/account/identities"));
		identities.value = data.identities || [];
		providers.value = data.providers || [];
		hasPassword.value = data.has_password !== false;
	} catch {
		error.value = "Unable to load linked sign-in methods.";
	} finally {
		loading.value = false;
	}
};

const linked = (providerID) => identities.value.some((item) => item.provider_id === providerID);

const startLink = (providerID) => {
	window.location.href = resolve(
		`/auth/oidc/link/${encodeURIComponent(providerID)}?return_to=${encodeURIComponent("/settings/accounts")}`,
	);
};

const unlink = async (providerID) => {
	busy.value = true;
	error.value = "";
	notice.value = "";
	try {
		await axios.delete(resolve(`/api/v1/account/identities?provider=${encodeURIComponent(providerID)}`));
		notice.value = "SSO identity unlinked.";
		await load();
	} catch (err) {
		error.value = err.response?.data || "Unable to unlink SSO identity.";
		if (typeof error.value !== "string") error.value = "Unable to unlink SSO identity.";
	} finally {
		busy.value = false;
	}
};

const setPassword = async () => {
	busy.value = true;
	error.value = "";
	notice.value = "";
	try {
		await axios.post(resolve("/api/v1/account/set-password"), { password: newPassword.value });
		newPassword.value = "";
		notice.value = "Local password saved.";
		await load();
	} catch {
		error.value = "Unable to set local password (use at least 12 characters).";
	} finally {
		busy.value = false;
	}
};

onMounted(load);
</script>

<template>
	<section class="devlab-account-security mt-4" data-account-security>
		<Card>
			<CardHeader class="flex-row items-start justify-between gap-4">
				<div class="grid gap-1.5">
					<h2 class="text-sm font-semibold tracking-tight">{{ t("Sign-in methods") }}</h2>
					<p class="text-sm text-muted-foreground">
						{{
							t(
								"Link SSO providers to this local account, or add a local password if you signed in with SSO only. Linking requires a recent sign-in.",
							)
						}}
					</p>
				</div>
			</CardHeader>
			<CardContent class="grid gap-4">
				<div
					v-if="error"
					class="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm"
					role="alert"
				>
					{{ t(String(error)) }}
				</div>
				<p v-if="notice" class="rounded-md border border-border bg-muted/50 px-3 py-2 text-sm" role="status">
					{{ t(notice) }}
				</p>
				<p v-if="loading" class="text-sm text-muted-foreground">{{ t("Loading…") }}</p>
				<template v-else>
					<ul class="divide-y divide-border rounded-lg border border-border" data-linked-identities>
						<li
							v-for="item in identities"
							:key="item.issuer + item.subject"
							class="flex flex-wrap items-center gap-3 px-3 py-2.5 text-sm hover:bg-muted/50"
						>
							<span class="min-w-0 flex-1 break-words"
								><strong class="font-semibold">{{ item.provider_id }}</strong> ·
								<code class="font-mono text-xs" dir="ltr" translate="no">{{ item.subject }}</code></span
							>
							<Button
								type="button"
								variant="outline"
								size="sm"
								:disabled="busy"
								@click="unlink(item.provider_id)"
							>
								{{ t("Unlink") }}
							</Button>
						</li>
						<li v-if="!identities.length" class="px-3 py-2.5 text-sm text-muted-foreground">
							{{ t("No SSO identities linked yet.") }}
						</li>
					</ul>
					<div class="flex flex-wrap items-center gap-2 empty:hidden" data-link-providers>
						<Button
							v-for="provider in providers"
							:key="provider.id"
							type="button"
							size="sm"
							:disabled="busy || linked(provider.id)"
							@click="startLink(provider.id)"
						>
							{{
								linked(provider.id)
									? t("Linked") + ": " + provider.display_name
									: t("Link") + " " + provider.display_name
							}}
						</Button>
					</div>
					<form
						v-if="!hasPassword"
						class="grid gap-4 rounded-lg border border-border bg-muted/30 p-4 sm:grid-cols-[minmax(0,1fr)_auto] sm:items-end"
						@submit.prevent="setPassword"
					>
						<div class="grid gap-1.5">
							<Label for="sso-local-password">{{ t("Set local password") }}</Label>
							<Input
								id="sso-local-password"
								v-model="newPassword"
								type="password"
								autocomplete="new-password"
								minlength="12"
								required
							/>
						</div>
						<Button type="submit" size="sm" variant="outline" :disabled="busy">
							{{ t("Save password") }}
						</Button>
					</form>
				</template>
			</CardContent>
		</Card>
	</section>
</template>
