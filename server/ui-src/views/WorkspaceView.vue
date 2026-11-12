<script setup>
import { computed, onMounted, ref } from "vue";
import axios from "axios";
import AppLayout from "../components/AppLayout.vue";
import { useCommon } from "../composables/useCommon";
import { t } from "../stores/locale";

const { resolve } = useCommon();
const sections = ref([]);
const query = ref("");
const loading = ref(true);
const error = ref("");
const visibleSections = computed(() => {
	const search = query.value.trim().toLocaleLowerCase();
	return sections.value
		.map((section) => ({
			...section,
			projects: section.projects.filter((project) =>
				`${project.name} ${section.group.name}`.toLocaleLowerCase().includes(search),
			),
		}))
		.filter((section) => !search || section.projects.length || section.error);
});

onMounted(async () => {
	try {
		const response = await axios.get(resolve("/api/v1/groups"));
		const groups = response.data.groups;
		const projects = await Promise.allSettled(
			groups.map((group) => axios.get(resolve(`/api/v1/groups/${encodeURIComponent(group.id)}/projects`))),
		);
		sections.value = groups.map((group, index) => ({
			group,
			projects: projects[index].status === "fulfilled" ? projects[index].value.data.projects : [],
			error: projects[index].status === "rejected",
		}));
	} catch {
		error.value = "Unable to load projects. Refresh and try again.";
	} finally {
		loading.value = false;
	}
});
</script>

<template>
	<AppLayout active-tab="overview" offcanvas-id="workspaceOffcanvas" :show-sidebar="false" :loading="loading ? 1 : 0">
		<main class="container-fluid devlab-workspace overflow-y-auto">
			<div class="devlab-workspace-intro">
				<div>
					<h1>{{ t("Your projects") }}</h1>
					<p>{{ t("Open a project to inspect its captured email, SMS and webhooks.") }}</p>
				</div>
				<RouterLink to="/settings" class="btn btn-outline-primary"
					><i class="bi bi-sliders" aria-hidden="true"></i> {{ t("Workspace settings") }}</RouterLink
				>
			</div>
			<div v-if="error" class="alert alert-danger" role="alert">{{ t(error) }}</div>
			<template v-else-if="!loading">
				<div class="devlab-project-toolbar">
					<h2>{{ t("Projects") }}</h2>
					<div class="devlab-project-search">
						<i class="bi bi-search" aria-hidden="true"></i
						><label for="workspace-search" class="visually-hidden">{{ t("Find a project") }}</label
						><input
							id="workspace-search"
							v-model="query"
							type="search"
							class="form-control"
							:placeholder="t('Find a project')"
						/>
					</div>
				</div>
				<div v-if="!sections.length" class="devlab-workspace-empty">
					<i class="bi bi-folder2-open" aria-hidden="true"></i>
					<h3>{{ t("No projects yet") }}</h3>
					<p>{{ t("Create a group and project in settings, or ask an administrator for access.") }}</p>
					<RouterLink to="/settings" class="btn btn-primary">{{ t("Open settings") }}</RouterLink>
				</div>
				<p v-else-if="!visibleSections.length" class="devlab-search-empty">
					{{ t("No projects match your search.") }}
				</p>
				<section v-for="section in visibleSections" :key="section.group.id" class="devlab-project-group">
					<div class="devlab-group-heading">
						<h3 dir="auto">{{ section.group.name }}</h3>
						<span v-if="!section.error">{{
							t(section.projects.length === 1 ? "{count} project" : "{count} projects", {
								count: section.projects.length,
							})
						}}</span>
					</div>
					<p v-if="section.error" class="text-danger" role="alert">
						{{ t("Unable to load projects in this group.") }}
					</p>
					<p v-else-if="!section.projects.length" class="text-muted small">
						{{ t("No projects have been shared with you in this group.") }}
					</p>
					<div v-else class="devlab-project-grid">
						<RouterLink
							v-for="project in section.projects"
							:key="project.id"
							class="devlab-project-card"
							:to="{ path: '/projects', query: { group: section.group.id, project: project.id } }"
						>
							<span class="devlab-project-card-icon"
								><i class="bi bi-folder2" aria-hidden="true"></i
							></span>
							<span class="devlab-project-card-body"
								><strong dir="auto">{{ project.name }}</strong
								><span>{{ t("Open inbox") }}</span></span
							>
							<i class="bi bi-arrow-right devlab-project-arrow" aria-hidden="true"></i>
						</RouterLink>
					</div>
				</section>
			</template>
		</main>
	</AppLayout>
</template>
