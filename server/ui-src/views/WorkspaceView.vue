<script setup>
import { computed, onMounted, ref } from "vue";
import { ArrowRight, FolderOpen, Folder, Search, SlidersHorizontal } from "lucide-vue-next";
import axios from "axios";
import AppLayout from "../components/AppLayout.vue";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { buttonVariants } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { cn } from "@/lib/utils";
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
		<main class="devlab-workspace overflow-y-auto px-3 py-4 md:px-6">
			<div class="devlab-workspace-intro mb-6 flex flex-wrap items-start justify-between gap-3">
				<div class="min-w-0 space-y-1">
					<h1 class="text-xl font-semibold tracking-tight">{{ t("Your projects") }}</h1>
					<p class="text-sm text-muted-foreground">
						{{ t("Open a project to inspect its captured email, SMS and webhooks.") }}
					</p>
				</div>
				<RouterLink to="/settings" :class="cn(buttonVariants({ variant: 'outline', size: 'sm' }), 'gap-1.5')">
					<SlidersHorizontal class="size-4 shrink-0" aria-hidden="true" /> {{ t("Workspace settings") }}
				</RouterLink>
			</div>
			<Alert v-if="error" variant="destructive" class="mb-4" role="alert">
				<AlertDescription>{{ t(error) }}</AlertDescription>
			</Alert>
			<template v-else-if="!loading">
				<div class="devlab-project-toolbar mb-4 flex flex-wrap items-center justify-between gap-3">
					<h2 class="text-sm font-semibold tracking-tight">{{ t("Projects") }}</h2>
					<div class="devlab-project-search relative min-w-[12rem] flex-1 sm:max-w-xs">
						<Search
							class="pointer-events-none absolute start-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground"
							aria-hidden="true"
						/>
						<label for="workspace-search" class="sr-only">{{ t("Find a project") }}</label>
						<Input
							id="workspace-search"
							v-model="query"
							type="search"
							class="ps-8"
							:placeholder="t('Find a project')"
						/>
					</div>
				</div>
				<div v-if="!sections.length" class="devlab-workspace-empty space-y-3 py-10 text-center">
					<FolderOpen class="size-8 text-muted-foreground" aria-hidden="true" />
					<h3 class="text-base font-semibold">{{ t("No projects yet") }}</h3>
					<p class="mx-auto max-w-md text-sm text-muted-foreground">
						{{ t("Create a group and project in settings, or ask an administrator for access.") }}
					</p>
					<RouterLink to="/settings" :class="buttonVariants({ variant: 'default', size: 'sm' })">{{
						t("Open settings")
					}}</RouterLink>
				</div>
				<p v-else-if="!visibleSections.length" class="devlab-search-empty text-sm text-muted-foreground">
					{{ t("No projects match your search.") }}
				</p>
				<section v-for="section in visibleSections" :key="section.group.id" class="devlab-project-group mb-6">
					<div class="devlab-group-heading mb-2 flex flex-wrap items-baseline justify-between gap-2">
						<h3 class="text-sm font-semibold" dir="auto">{{ section.group.name }}</h3>
						<span v-if="!section.error" class="text-xs text-muted-foreground">{{
							t(section.projects.length === 1 ? "{count} project" : "{count} projects", {
								count: section.projects.length,
							})
						}}</span>
					</div>
					<p v-if="section.error" class="text-sm text-destructive" role="alert">
						{{ t("Unable to load projects in this group.") }}
					</p>
					<p v-else-if="!section.projects.length" class="text-xs text-muted-foreground">
						{{ t("No projects have been shared with you in this group.") }}
					</p>
					<div v-else class="devlab-project-grid grid gap-2 sm:grid-cols-2 xl:grid-cols-3">
						<RouterLink
							v-for="project in section.projects"
							:key="project.id"
							v-tilt
							class="devlab-project-card mp-card-interactive group flex items-center gap-3 rounded-lg border border-border bg-card p-3 text-card-foreground no-underline transition-[transform,box-shadow,background-color] duration-150 ease-out hover:bg-accent/40"
							:to="{ path: '/projects', query: { group: section.group.id, project: project.id } }"
						>
							<span
								class="devlab-project-card-icon grid size-9 shrink-0 place-items-center rounded-md bg-muted text-muted-foreground"
							>
								<Folder class="size-4" aria-hidden="true" />
							</span>
							<span class="devlab-project-card-body min-w-0 flex-1"
								><strong class="block truncate text-sm" dir="auto">{{ project.name }}</strong
								><span class="text-xs text-muted-foreground">{{ t("Open inbox") }}</span></span
							>
							<ArrowRight
								class="devlab-project-arrow size-4 text-muted-foreground transition-transform duration-150 group-hover:translate-x-0.5 rtl:-scale-x-100 rtl:group-hover:-translate-x-0.5"
								aria-hidden="true"
							/>
						</RouterLink>
					</div>
				</section>
			</template>
		</main>
	</AppLayout>
</template>
