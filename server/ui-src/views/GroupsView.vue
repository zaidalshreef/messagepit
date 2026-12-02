<script setup>
import { onMounted, ref } from "vue";
import { ArrowLeft, Users } from "lucide-vue-next";
import axios from "axios";
import AppLayout from "../components/AppLayout.vue";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useCommon } from "../composables/useCommon";
import { locale, t } from "../stores/locale";

const { resolve } = useCommon();
const openWorkspace = document.getElementById("app")?.dataset.openWorkspace === "true";
const groups = ref([]);
const members = ref([]);
const selected = ref(null);
const currentUser = ref(null);
const groupName = ref("");
const subject = ref("");
const error = ref("");
const busy = ref(false);

function showError(err) {
	const message = err.response?.data;
	error.value = typeof message === "string" ? message.trim() : "Unable to update groups. Please try again.";
}

async function loadGroups() {
	const response = await axios.get(resolve("/api/v1/groups"));
	groups.value = response.data.groups;
}

async function selectGroup(group) {
	selected.value = group;
	members.value = [];
	error.value = "";
	try {
		const response = await axios.get(resolve(`/api/v1/groups/${group.id}/members`));
		if (selected.value?.id === group.id) members.value = response.data.members;
	} catch (err) {
		showError(err);
	}
}

async function createGroup() {
	if (!groupName.value.trim() || busy.value) return;
	busy.value = true;
	error.value = "";
	try {
		const response = await axios.post(resolve("/api/v1/groups"), { name: groupName.value.trim() });
		groupName.value = "";
		await loadGroups();
		await selectGroup(response.data);
	} catch (err) {
		showError(err);
	} finally {
		busy.value = false;
	}
}

async function deleteGroup() {
	if (
		!selected.value ||
		busy.value ||
		!window.confirm(t("Delete the group “{name}”?", { name: selected.value.name }))
	)
		return;
	busy.value = true;
	error.value = "";
	try {
		await axios.delete(resolve(`/api/v1/groups/${selected.value.id}`));
		selected.value = null;
		members.value = [];
		await loadGroups();
	} catch (err) {
		showError(err);
	} finally {
		busy.value = false;
	}
}

async function addMember() {
	if (!selected.value || !subject.value.trim() || busy.value) return;
	busy.value = true;
	error.value = "";
	try {
		await axios.post(resolve(`/api/v1/groups/${selected.value.id}/members`), { subject: subject.value.trim() });
		subject.value = "";
		await selectGroup(selected.value);
	} catch (err) {
		showError(err);
	} finally {
		busy.value = false;
	}
}

async function removeMember(member) {
	if (!selected.value || busy.value) return;
	busy.value = true;
	error.value = "";
	try {
		await axios.delete(resolve(`/api/v1/groups/${selected.value.id}/members`), {
			data: { issuer: member.issuer, subject: member.subject },
		});
		await selectGroup(selected.value);
	} catch (err) {
		showError(err);
	} finally {
		busy.value = false;
	}
}

onMounted(async () => {
	busy.value = true;
	try {
		const response = await axios.get(resolve("/api/v1/me"));
		currentUser.value = response.data;
		await loadGroups();
	} catch (err) {
		showError(err);
	} finally {
		busy.value = false;
	}
});
</script>

<template>
	<AppLayout
		active-tab="settings"
		offcanvas-id="groupsOffcanvas"
		:offcanvas-title="t('Groups')"
		:show-sidebar="false"
		:loading="busy ? 1 : 0"
	>
		<main class="devlab-workspace overflow-y-auto px-3 py-4 md:px-6">
			<RouterLink to="/settings" class="devlab-back-link"
				><ArrowLeft class="size-4 shrink-0 rtl:-scale-x-100" aria-hidden="true" /> {{ t("Workspace settings") }}</RouterLink
			>
			<div class="devlab-page-heading">
				<div>
					<h1>{{ t("Groups") }}</h1>
					<p v-if="openWorkspace">{{ t("Organize projects into groups.") }}</p>
					<p v-else>{{ t("Manage group membership. Project access is granted separately.") }}</p>
					<p v-if="locale === 'ar'" class="mt-1">
						{{ t("Some settings, errors and legacy pages are available in English only.") }}
					</p>
				</div>
			</div>
			<div
				v-if="error"
				class="mb-3 rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm"
				role="alert"
				dir="auto"
			>
				{{ t(error) }}
			</div>
			<form v-if="currentUser?.admin" class="mb-4 flex gap-2" @submit.prevent="createGroup">
				<label class="sr-only" for="group-name">{{ t("Group name") }}</label>
				<Input
					id="group-name"
					v-model="groupName"
					class="min-w-0 flex-1"
					:placeholder="t('Group name')"
					dir="auto"
					:maxlength="100"
					name="group-name"
					autocomplete="off"
				/>
				<Button type="submit" class="shrink-0" :disabled="busy || !groupName.trim()">
					{{ t("Create group") }}
				</Button>
			</form>
			<div class="grid gap-4 md:grid-cols-[minmax(0,1fr)_minmax(0,2fr)]">
				<div class="min-w-0">
					<p v-if="!groups.length" class="text-muted-foreground text-sm">{{ t("No groups available.") }}</p>
					<div v-else class="mp-stagger flex flex-col gap-1">
						<button
							v-for="(group, index) in groups"
							:key="group.id"
							type="button"
							class="flex min-h-9 w-full items-center gap-2 rounded-md border border-border bg-card px-2.5 py-2 text-start text-sm transition-[background-color,border-color,transform] duration-150 ease-out"
							:class="selected?.id === group.id ? 'border-primary/40 bg-primary/15 font-semibold shadow-[inset_2px_0_0_var(--primary)]'
									: 'hover:bg-accent'
							"
							:style="{ '--mp-i': index }"
							:aria-pressed="selected?.id === group.id"
							@click="selectGroup(group)"
						>
							<Users class="size-4 text-muted-foreground" aria-hidden="true" />
							<bdi class="min-w-0 truncate" dir="auto">{{ group.name }}</bdi>
						</button>
					</div>
				</div>
				<div class="min-w-0">
					<div v-if="selected" :key="selected.id" class="mp-card mp-enter p-5 text-card-foreground">
						<div class="mb-3 flex items-center justify-between gap-2">
							<h2 class="mb-0 text-base font-semibold tracking-tight">
								<bdi dir="auto">{{ selected.name }}</bdi>
							</h2>
							<Button
								v-if="currentUser?.admin"
								variant="destructive"
								size="sm"
								:disabled="busy"
								@click="deleteGroup"
							>
								{{ t("Delete group") }}
							</Button>
						</div>
						<form
							v-if="currentUser?.admin && !openWorkspace"
							class="mb-3 flex gap-2"
							@submit.prevent="addMember"
						>
							<label class="sr-only" for="member-subject">{{ t("Username or member subject ID") }}</label>
							<Input
								id="member-subject"
								v-model="subject"
								class="min-w-0 flex-1"
								:placeholder="
									t(currentUser?.issuer === 'messagepit:local' ? 'Username' : 'Member subject ID')
								"
								dir="auto"
								:maxlength="255"
								name="member-subject"
								autocomplete="off"
								spellcheck="false"
							/>
							<Button
								type="submit"
								variant="outline"
								class="shrink-0"
								:disabled="busy || !subject.trim()"
							>
								{{ t("Add member") }}
							</Button>
						</form>
						<p v-if="openWorkspace" class="text-muted-foreground mb-0 text-sm">
							{{ t("Everyone can access projects in this workspace.") }}
						</p>
						<p v-else-if="!members.length" class="text-muted-foreground mb-0 text-sm">
							{{ t("No members in this group.") }}
						</p>
						<ul v-else class="divide-y divide-border rounded-md border border-border">
							<li
								v-for="member in members"
								:key="member.issuer + member.subject"
								class="flex items-center justify-between gap-2 px-3 py-2"
							>
								<bdi class="min-w-0 break-words text-sm" dir="auto">{{ member.subject }}</bdi>
								<Button
									v-if="currentUser?.admin"
									variant="destructive"
									size="sm"
									:disabled="busy"
									:aria-label="t('Remove {subject}', { subject: member.subject })"
									@click="removeMember(member)"
								>
									{{ t("Remove") }}
								</Button>
							</li>
						</ul>
					</div>
					<div
						v-else
						v-tilt
						class="mp-card mp-enter grid justify-items-center gap-2 border-dashed p-10 text-center"
					>
						<span class="grid size-12 place-items-center rounded-xl bg-primary/10 text-xl text-primary">
							<Users class="size-5" aria-hidden="true" />
						</span>
						<h2 class="mb-0 text-base font-semibold tracking-tight">{{ t("Select a group") }}</h2>
						<p class="text-muted-foreground mb-0 max-w-sm text-sm">
							{{ t("Choose a group to view its members and access.") }}
						</p>
					</div>
				</div>
			</div>
		</main>
	</AppLayout>
</template>
