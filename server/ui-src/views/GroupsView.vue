<script setup>
import { onMounted, ref } from "vue";
import axios from "axios";
import AppLayout from "../components/AppLayout.vue";
import LocalAccounts from "../components/LocalAccounts.vue";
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
		active-tab="groups"
		offcanvas-id="groupsOffcanvas"
		:offcanvas-title="t('Groups')"
		:show-sidebar="false"
		:loading="busy ? 1 : 0"
	>
		<main class="container-fluid devlab-workspace overflow-y-auto">
			<div class="devlab-page-heading">
				<div>
					<h1>{{ t("Groups") }}</h1>
					<p v-if="openWorkspace">{{ t("Organize projects into groups.") }}</p>
					<p v-else>{{ t("Manage group membership. Project access is granted separately.") }}</p>
					<p v-if="locale === 'ar'" class="mt-1">
						{{ t("Some settings, errors, sign-in and legacy pages are available in English only.") }}
					</p>
				</div>
			</div>
			<div v-if="error" class="alert alert-danger" role="alert" dir="auto">{{ t(error) }}</div>
			<details v-if="currentUser?.issuer === 'messagepit:local'" class="devlab-environment-settings mb-4">
				<summary>
					{{ t("Local account settings") }}
					<span v-if="locale === 'ar'" class="text-muted">({{ t("Available in English") }})</span>
				</summary>
				<div :lang="locale === 'ar' ? 'en' : undefined" :dir="locale === 'ar' ? 'ltr' : undefined">
					<LocalAccounts :admin="currentUser.admin" />
				</div>
			</details>
			<form v-if="currentUser?.admin" class="d-flex gap-2 mb-4" @submit.prevent="createGroup">
				<label class="visually-hidden" for="group-name">{{ t("Group name") }}</label>
				<input
					id="group-name"
					v-model="groupName"
					class="form-control"
					:placeholder="t('Group name')"
					dir="auto"
					maxlength="100"
				/>
				<button class="btn btn-primary text-nowrap" :disabled="busy || !groupName.trim()">
					{{ t("Create group") }}
				</button>
			</form>
			<div class="row g-4">
				<div class="col-md-4">
					<p v-if="!groups.length" class="text-muted">{{ t("No groups available.") }}</p>
					<div v-else class="list-group devlab-project-list">
						<button
							v-for="group in groups"
							:key="group.id"
							class="list-group-item list-group-item-action"
							:class="{ active: selected?.id === group.id }"
							:aria-pressed="selected?.id === group.id"
							@click="selectGroup(group)"
						>
							<i class="bi bi-people" aria-hidden="true"></i><bdi dir="auto">{{ group.name }}</bdi>
						</button>
					</div>
				</div>
				<div class="col-md-8">
					<div v-if="selected" class="card">
						<div class="card-body">
							<div class="d-flex justify-content-between align-items-center gap-2 mb-3">
								<h2 class="h5 mb-0">
									<bdi dir="auto">{{ selected.name }}</bdi>
								</h2>
								<button
									v-if="currentUser?.admin"
									class="btn btn-sm btn-outline-danger"
									:disabled="busy"
									@click="deleteGroup"
								>
									{{ t("Delete group") }}
								</button>
							</div>
							<form
								v-if="currentUser?.admin && !openWorkspace"
								class="d-flex gap-2 mb-3"
								@submit.prevent="addMember"
							>
								<label class="visually-hidden" for="member-subject">{{
									t("Username or member subject ID")
								}}</label>
								<input
									id="member-subject"
									v-model="subject"
									class="form-control"
									:placeholder="
										t(currentUser?.issuer === 'messagepit:local' ? 'Username' : 'Member subject ID')
									"
									dir="auto"
									maxlength="255"
								/>
								<button class="btn btn-outline-primary text-nowrap" :disabled="busy || !subject.trim()">
									{{ t("Add member") }}
								</button>
							</form>
							<p v-if="openWorkspace" class="text-muted mb-0">
								{{ t("Everyone can access projects in this workspace.") }}
							</p>
							<p v-else-if="!members.length" class="text-muted mb-0">
								{{ t("No members in this group.") }}
							</p>
							<ul v-else class="list-group list-group-flush">
								<li
									v-for="member in members"
									:key="member.issuer + member.subject"
									class="list-group-item d-flex justify-content-between align-items-center gap-2"
								>
									<bdi class="text-break" dir="auto">{{ member.subject }}</bdi>
									<button
										v-if="currentUser?.admin"
										class="btn btn-sm btn-outline-danger"
										:disabled="busy"
										:aria-label="t('Remove {subject}', { subject: member.subject })"
										@click="removeMember(member)"
									>
										{{ t("Remove") }}
									</button>
								</li>
							</ul>
						</div>
					</div>
					<div v-else class="card devlab-empty-project">
						<div class="card-body">
							<i class="bi bi-people" aria-hidden="true"></i>
							<h2>{{ t("Select a group") }}</h2>
							<p>{{ t("Choose a group to view its members and access.") }}</p>
						</div>
					</div>
				</div>
			</div>
		</main>
	</AppLayout>
</template>
