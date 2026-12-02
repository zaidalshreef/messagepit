<script setup>
import { onMounted, ref } from "vue";
import axios from "axios";
import { ChevronDown } from "lucide-vue-next";
import { useCommon } from "../composables/useCommon";
import { t } from "../stores/locale";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";

const props = defineProps({ admin: { type: Boolean, default: false } });
const { resolve } = useCommon();
const users = ref([]);
const username = ref("");
const password = ref("");
const currentPassword = ref("");
const newPassword = ref("");
const resetUsername = ref("");
const resetPassword = ref("");
const busy = ref(false);
const error = ref("");
const notice = ref("");
const accountErrors = new Set([
	"Username must use 3–64 lowercase letters, digits, dots, underscores or hyphens; password must be 12–72 bytes",
	"Username already exists",
	"Local user not found",
	"Cannot disable the local administrator",
	"Invalid credentials",
	"Administrator access required",
	"Authentication required",
	"Invalid origin",
	"Secure connection required",
	"Invalid request",
]);

function showError(err, fallback = "Unable to update the account. Please try again.") {
	const message = err?.response?.data;
	const safeMessage = typeof message === "string" ? message.trim() : "";
	if (accountErrors.has(safeMessage)) error.value = safeMessage;
	else if (!err?.response && fallback === "Unable to update the account. Please try again.") {
		error.value = "Could not confirm the change. Refresh before trying again.";
	} else error.value = fallback;
}

async function loadUsers() {
	const response = await axios.get(resolve("/api/v1/local-users"));
	if (!Array.isArray(response.data?.users)) throw new Error("Invalid local user list");
	users.value = response.data.users;
}

async function createUser() {
	if (busy.value) return;
	busy.value = true;
	error.value = "";
	notice.value = "";
	try {
		await axios.post(resolve("/api/v1/local-users"), { username: username.value, password: password.value });
		username.value = "";
		try {
			await loadUsers();
		} catch {
			error.value = "User created, but the list could not be refreshed. Reload to see it.";
			return;
		}
		notice.value = "User created. Add them to a group and grant project access separately.";
	} catch (err) {
		showError(err);
	} finally {
		password.value = "";
		busy.value = false;
	}
}

async function disableUser(user) {
	if (
		busy.value ||
		!window.confirm(
			t("Disable {username} and remove their group and project access?", {
				username: `\u2068${user.username}\u2069`,
			}),
		)
	)
		return;
	busy.value = true;
	error.value = "";
	notice.value = "";
	try {
		await axios.delete(resolve(`/api/v1/local-users/${encodeURIComponent(user.username)}`));
		if (resetUsername.value === user.username) {
			resetUsername.value = "";
			resetPassword.value = "";
		}
		try {
			await loadUsers();
		} catch {
			error.value = "User disabled, but the list could not be refreshed. Reload to see it.";
			return;
		}
		notice.value = "User disabled and access removed.";
	} catch (err) {
		showError(err);
	} finally {
		busy.value = false;
	}
}

async function resetUserPassword() {
	if (busy.value || !resetUsername.value) return;
	busy.value = true;
	error.value = "";
	notice.value = "";
	try {
		await axios.post(resolve(`/api/v1/local-users/${encodeURIComponent(resetUsername.value)}/password`), {
			password: resetPassword.value,
		});
		resetUsername.value = "";
		notice.value = "Password reset. The user must sign in again.";
	} catch (err) {
		showError(err);
	} finally {
		resetPassword.value = "";
		busy.value = false;
	}
}

async function changePassword() {
	if (busy.value) return;
	busy.value = true;
	error.value = "";
	notice.value = "";
	try {
		await axios.post(resolve("/api/v1/local-password"), {
			current_password: currentPassword.value,
			new_password: newPassword.value,
		});
		window.location.assign(resolve("/auth/login"));
	} catch (err) {
		showError(err);
	} finally {
		currentPassword.value = "";
		newPassword.value = "";
		busy.value = false;
	}
}

onMounted(async () => {
	if (!props.admin) return;
	try {
		await loadUsers();
	} catch (err) {
		showError(err, "Unable to load users. Refresh and try again.");
	}
});
</script>

<template>
	<section id="local-accounts" class="mb-4" aria-labelledby="local-accounts-title">
		<Card>
			<CardHeader class="flex-row items-start justify-between gap-4">
				<h2 id="local-accounts-title" class="text-sm font-semibold tracking-tight">
					{{ t("Local accounts") }}
				</h2>
			</CardHeader>
			<CardContent class="grid gap-4">
				<div
					v-if="error"
					class="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm"
					role="alert"
				>
					{{ t(error) }}
				</div>
				<p v-if="notice" class="rounded-md border border-border bg-muted/50 px-3 py-2 text-sm" role="status">
					{{ t(notice) }}
				</p>
				<details class="group rounded-lg border border-border bg-card">
					<summary
						class="flex cursor-pointer list-none items-center justify-between gap-2 rounded-lg px-4 py-3 text-sm font-medium outline-none transition-[box-shadow] duration-150 ease-out focus-visible:ring-2 focus-visible:ring-ring motion-reduce:transition-none [&::-webkit-details-marker]:hidden"
					>
						{{ t("Change my password") }}
						<ChevronDown
							class="size-4 text-muted-foreground transition-transform duration-200 group-open:rotate-180 motion-reduce:transition-none"
							aria-hidden="true"
						/>
					</summary>
					<div class="border-t border-border px-4 py-3">
						<form
							class="grid gap-4 rounded-lg border border-border bg-muted/30 p-4 sm:grid-cols-2"
							@submit.prevent="changePassword"
						>
							<div class="grid gap-1.5">
								<Label for="current-password">{{ t("Current password") }}</Label>
								<Input
									id="current-password"
									v-model="currentPassword"
									type="password"
									autocomplete="current-password"
									required
									maxlength="72"
								/>
							</div>
							<div class="grid gap-1.5">
								<Label for="new-password">{{ t("New password") }}</Label>
								<Input
									id="new-password"
									v-model="newPassword"
									type="password"
									autocomplete="new-password"
									required
									maxlength="72"
								/>
							</div>
							<p class="text-xs text-muted-foreground sm:col-span-2">
								{{ t("Use 12–72 UTF-8 bytes. You will sign in again after changing it.") }}
							</p>
							<div class="flex justify-end sm:col-span-2">
								<Button type="submit" size="sm" variant="outline" :disabled="busy">{{
									t("Change")
								}}</Button>
							</div>
						</form>
					</div>
				</details>
				<template v-if="admin">
					<div class="grid gap-3">
						<h3 class="text-sm font-semibold tracking-tight">{{ t("Create a user") }}</h3>
						<form
							class="grid gap-4 rounded-lg border border-border bg-muted/30 p-4 sm:grid-cols-2"
							@submit.prevent="createUser"
						>
							<div class="grid gap-1.5">
								<Label for="local-username">{{ t("Username") }}</Label>
								<Input
									id="local-username"
									v-model="username"
									autocomplete="off"
									dir="ltr"
									autocapitalize="none"
									spellcheck="false"
									required
									pattern="[a-z0-9][a-z0-9._\-]{2,63}"
									maxlength="64"
								/>
							</div>
							<div class="grid gap-1.5">
								<Label for="local-user-password">{{ t("Temporary password") }}</Label>
								<Input
									id="local-user-password"
									v-model="password"
									type="password"
									autocomplete="new-password"
									required
									maxlength="72"
								/>
							</div>
							<p class="text-xs text-muted-foreground sm:col-span-2">
								{{
									t(
										"Usernames are lowercase; passwords use 12–72 UTF-8 bytes. Share the temporary password securely.",
									)
								}}
							</p>
							<div class="flex justify-end sm:col-span-2">
								<Button type="submit" size="sm" :disabled="busy">{{ t("Create user") }}</Button>
							</div>
						</form>
					</div>
					<ul v-if="users.length" class="divide-y divide-border rounded-lg border border-border">
						<li
							v-for="user in users"
							:key="user.username"
							class="flex flex-wrap items-center gap-3 px-3 py-2.5 text-sm hover:bg-muted/50"
						>
							<span class="flex min-w-0 flex-1 flex-wrap items-center gap-2 break-words"
								><bdi dir="ltr" class="font-medium">{{ user.username }}</bdi>
								<Badge v-if="user.admin" variant="secondary">{{ t("Administrator") }}</Badge
								><Badge v-else-if="user.disabled" variant="outline">{{ t("Disabled") }}</Badge></span
							>
							<div v-if="!user.admin && !user.disabled" class="flex flex-wrap items-center gap-2">
								<Button
									variant="outline"
									size="sm"
									:disabled="busy"
									:aria-label="t('Reset password for {username}', { username: user.username })"
									@click="
										resetUsername = user.username;
										resetPassword = '';
									"
								>
									{{ t("Reset password") }}
								</Button>
								<Button
									variant="ghost"
									size="sm"
									class="text-destructive hover:text-destructive"
									:disabled="busy"
									:aria-label="t('Disable {username}', { username: user.username })"
									@click="disableUser(user)"
								>
									{{ t("Disable") }}
								</Button>
							</div>
						</li>
					</ul>
					<form
						v-if="resetUsername"
						class="grid gap-4 rounded-lg border border-border bg-muted/30 p-4"
						@submit.prevent="resetUserPassword"
					>
						<div class="grid gap-1.5">
							<Label for="reset-password">
								{{ t("New temporary password for") }} <bdi dir="ltr">{{ resetUsername }}</bdi>
							</Label>
							<Input
								id="reset-password"
								v-model="resetPassword"
								type="password"
								autocomplete="new-password"
								required
								maxlength="72"
							/>
						</div>
						<div class="flex flex-wrap items-center justify-end gap-2">
							<Button type="submit" size="sm" variant="outline" :disabled="busy">{{ t("Reset") }}</Button>
							<Button
								type="button"
								size="sm"
								variant="ghost"
								:disabled="busy"
								@click="
									resetUsername = '';
									resetPassword = '';
								"
							>
								{{ t("Cancel") }}
							</Button>
						</div>
					</form>
				</template>
			</CardContent>
		</Card>
	</section>
</template>
