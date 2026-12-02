<script setup>
import { computed, onMounted, ref, watch } from "vue";
import axios from "axios";
import {
	AlertCircle,
	ArrowLeftRight,
	AtSign,
	BookOpen,
	Braces,
	CalendarDays,
	ChevronDown,
	ChevronRight,
	Contrast,
	FileText,
	FolderOpen,
	History,
	Inbox,
	Info,
	Key,
	Languages,
	Layers,
	Mail,
	MailOpen,
	MessageSquareText,
	Palette,
	Plug,
	ShieldCheck,
	SlidersHorizontal,
	Sparkles,
	UserCog,
	Users,
	UserCircle,
	Wrench,
	Server,
} from "lucide-vue-next";
import AppLayout from "../components/AppLayout.vue";
import AuditLog from "../components/AuditLog.vue";
import SettingsNav from "../components/settings/SettingsNav.vue";
import SettingsOtpRow from "../components/settings/SettingsOtpRow.vue";
import SettingsRow from "../components/settings/SettingsRow.vue";
import SettingsSection from "../components/settings/SettingsSection.vue";
import SettingsToolCard from "../components/settings/SettingsToolCard.vue";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { NativeSelect } from "@/components/ui/native-select";
import { useCommon } from "../composables/useCommon";
import { locale, setLocale, t } from "../stores/locale";
import { mailbox } from "../stores/mailbox";
import { setThemePreference, themePreference } from "../stores/theme";
import { workspaceSelection } from "../stores/workspace";

const { resolve } = useCommon();
/* Form controls keep a 3:1 boundary against the card in both themes (WCAG 1.4.11). */
const controlBorder = "border-[color-mix(in_srgb,var(--muted-foreground)_70%,var(--card))]";
const localAuth = document.getElementById("app")?.dataset.localAuth === "true";
const openWorkspace = document.getElementById("app")?.dataset.openWorkspace === "true";
const mailboxAccess = document.getElementById("app")?.dataset.mailboxAccess !== "false";
const user = ref(null);
const error = ref("");
const environmentName = ref("");
let environmentRequest = 0;

const themeOptions = computed(() => [
	{ value: "light", label: t("Light") },
	{ value: "dark", label: t("Dark") },
	{ value: "auto", label: t("System") },
]);
const languages = [
	{ value: "en", label: "English" },
	{ value: "ar", label: "العربية" },
];

const theme = computed({
	get: () => themePreference.value,
	set: setThemePreference,
});

const canManageAI = computed(() => !!user.value?.admin || openWorkspace);
const canViewAudit = computed(() => !!user.value?.admin && !openWorkspace);

function toolRoute(view) {
	const query = { view, channel: "email" };
	if (workspaceSelection.groupID) query.group = workspaceSelection.groupID;
	if (workspaceSelection.projectID) query.project = workspaceSelection.projectID;
	if (workspaceSelection.environmentID) query.environment = workspaceSelection.environmentID;
	return { path: "/projects", query };
}

const environmentSettingsRoute = { path: "/settings/projects", hash: "#environment-settings" };

const navItems = computed(() => [
	...(localAuth ? [{ id: "settings-account", label: t("Account"), icon: UserCircle }] : []),
	{ id: "settings-access", label: t("Access and organization"), icon: Users },
	{ id: "settings-environment", label: t("Environment"), icon: Server },
	{ id: "settings-appearance", label: t("Appearance and language"), icon: Palette },
	{ id: "settings-connection", label: t("Connection and documentation"), icon: Plug },
	{ id: "settings-tools", label: t("Advanced tools"), icon: Wrench },
	...(mailboxAccess ? [{ id: "instance-captures", label: t("Email, SMS and Webhooks"), icon: Inbox }] : []),
]);

const tools = computed(() => [
	{
		item: "scheduled",
		to: toolRoute("scheduled"),
		icon: CalendarDays,
		title: t("Scheduled emails"),
		description: t("Inspect and manage scheduled email sends."),
	},
	{
		item: "http-mocks",
		to: toolRoute("mocks"),
		icon: Braces,
		title: t("HTTP mocks"),
		description: t("Configure API mock responses for the selected environment inbox."),
	},
	{
		item: "api-collections",
		to: toolRoute("api-collections"),
		icon: Layers,
		title: t("API collections"),
		description: t("Browse saved API request collections."),
	},
	{
		item: "templates",
		to: toolRoute("templates"),
		icon: FileText,
		title: t("Email templates"),
		description: t("Edit email templates for this environment."),
	},
	{
		item: "address-check",
		to: toolRoute("address-check"),
		icon: AtSign,
		title: t("Check email addresses"),
		description: t("Validate email addresses for this environment."),
	},
	...(canManageAI.value
		? [
				{
					item: "ai",
					to: "/settings/ai",
					icon: Sparkles,
					title: t("AI providers"),
					description: t("Manage approved AI providers and models."),
				},
			]
		: []),
	...(mailboxAccess
		? [
				{
					item: "analysis",
					to: "/mailbox",
					icon: ShieldCheck,
					title: t("Email analysis"),
					description: t(
						"Open instance email, then run analysis with an explicit action on a selected message.",
					),
					attrs: { "data-settings-explicit": "analysis", "data-settings-locale": "body-localized" },
				},
			]
		: []),
]);

const channels = computed(() => [
	{
		item: "mailbox-email",
		to: "/projects?channel=email",
		icon: Mail,
		label: t("Email"),
		action: t("Open Email"),
	},
	{
		item: "mailbox-sms",
		to: "/projects?channel=sms",
		icon: MessageSquareText,
		label: t("SMS"),
		action: t("Open SMS"),
	},
	{
		item: "mailbox-webhooks",
		to: "/projects?channel=webhooks",
		icon: ArrowLeftRight,
		label: t("Webhooks"),
		action: t("Open Webhooks"),
	},
]);

const emailClientSteps = computed(() => [
	t("Download the .eml file with Open in email client."),
	t("Windows Outlook (classic): double-click the file, or choose Open with Outlook."),
	t("New Outlook or Outlook on the web: drag the .eml onto the reading pane."),
	t("Apple Mail or Thunderbird: open or drag the .eml file."),
	t("Gmail cannot open a local .eml directly; attach the file to a draft to yourself."),
]);

const otpEnvironment = computed(() =>
	workspaceSelection.environmentID ? { id: workspaceSelection.environmentID } : null,
);

watch(
	() => [workspaceSelection.projectID, workspaceSelection.environmentID],
	async ([projectID, environmentID]) => {
		const request = ++environmentRequest;
		environmentName.value = "";
		if (!projectID || !environmentID) return;
		try {
			const response = await axios.get(resolve(`/api/v1/projects/${encodeURIComponent(projectID)}/environments`));
			if (request !== environmentRequest) return;
			environmentName.value = response.data.environments?.find((item) => item.id === environmentID)?.name || "";
		} catch {
			// The badge is informational; the top bar remains the source of truth for the selection.
		}
	},
	{ immediate: true },
);

onMounted(async () => {
	try {
		user.value = (await axios.get(resolve("/api/v1/me"))).data;
	} catch {
		// Open workspace hubs remain fully usable from data-open-workspace gating.
		// Do not paint a fatal banner when only identity text would change.
		if (openWorkspace) {
			user.value = { admin: true, issuer: "messagepit:open", subject: "open-workspace" };
		} else {
			error.value = "Unable to load settings. Refresh and try again.";
		}
	}
});
</script>

<template>
	<AppLayout active-tab="settings" offcanvas-id="settingsOffcanvas" :show-sidebar="false">
		<div
			class="devlab-workspace devlab-settings-hub overflow-y-auto px-3 py-4 motion-safe:scroll-smooth md:px-6"
			data-settings-ia="hub"
		>
			<header class="devlab-workspace-intro mp-enter">
				<div>
					<h1 class="text-balance tracking-tight">{{ t("Workspace settings") }}</h1>
					<p class="text-pretty">
						{{
							t(
								"Organize access, environments, appearance, connection guidance, API docs, developer tools, and instance captures.",
							)
						}}
					</p>
				</div>
			</header>

			<div
				v-if="error"
				class="mb-6 flex max-w-4xl items-start gap-2 rounded-lg border border-destructive/40 bg-destructive/10 px-3.5 py-2.5 text-sm"
				role="alert"
				data-settings-identity="error"
			>
				<AlertCircle class="mt-px size-4 text-destructive" aria-hidden="true" />
				<span>{{ t(error) }}</span>
			</div>

			<div
				class="grid max-w-6xl grid-cols-1 items-start gap-y-5 lg:grid-cols-[13rem_minmax(0,1fr)] lg:gap-x-10"
				data-settings-layout="sidebar"
			>
				<SettingsNav :items="navItems" class="mp-enter min-w-0 lg:sticky lg:top-6" />

				<div class="mp-stagger grid min-w-0 max-w-4xl gap-4" data-settings-layout="dense">
					<SettingsSection
						v-if="localAuth"
						id="settings-account"
						heading-id="settings-account-title"
						:title="t('Account')"
						:description="t('Local users and passwords for this DevLab workspace.')"
						data-settings-section="account"
						style="--mp-i: 0"
					>
						<div
							v-if="user?.subject"
							class="flex flex-wrap items-center gap-x-2 gap-y-1 bg-muted/40 px-4 py-2 text-xs text-muted-foreground"
							data-settings-identity="signed-in"
						>
							<span>{{ t("Signed in as") }}</span>
							<bdi dir="ltr"
								><code
									class="rounded-md bg-background px-1.5 py-0.5 font-mono text-xs text-foreground"
									>{{ user.subject }}</code
								></bdi
							>
							<Badge
								v-if="user.admin"
								variant="outline"
								class="bg-background font-medium"
								data-settings-identity-role="admin"
								>{{ t("Administrator") }}</Badge
							>
						</div>
						<SettingsRow
							to="/settings/accounts"
							:icon="UserCog"
							:title="t('Accounts')"
							:description="
								t(user?.admin ? 'Manage local users and passwords.' : 'Change your password.')
							"
							data-settings-item="accounts"
						/>
						<SettingsRow
							to="/settings/accounts"
							:icon="ShieldCheck"
							:title="t('Change my password')"
							:description="t('Open account settings to change your local password.')"
							data-settings-item="password"
						/>
					</SettingsSection>

					<SettingsSection
						id="settings-access"
						heading-id="settings-access-region-title"
						:title="t('Access and organization')"
						:description="t('Projects, groups, and local accounts for this workspace.')"
						data-settings-region="access"
						style="--mp-i: 1"
					>
						<div
							class="divide-y divide-border"
							role="group"
							aria-labelledby="settings-users-title"
							data-settings-section="users-grants"
						>
							<h3
								id="settings-users-title"
								class="m-0 bg-muted/40 px-4 py-1.5 text-xs leading-5 font-medium tracking-tight text-muted-foreground"
							>
								{{ t("Users and grants") }}
							</h3>
							<SettingsRow
								to="/settings/projects"
								:icon="FolderOpen"
								:title="t('Projects and environments')"
								:description="
									t(
										user?.admin || openWorkspace
											? 'Create projects and manage environments, access and credentials.'
											: 'View project access, environments and connections.',
									)
								"
								data-settings-item="projects"
							/>
							<SettingsRow
								to="/groups"
								:icon="Users"
								:title="t('Groups and members')"
								:description="
									t(
										user?.admin || openWorkspace
											? 'Organize projects and manage group membership.'
											: 'View your groups and their members.',
									)
								"
								data-settings-item="groups"
							/>
						</div>
					</SettingsSection>

					<SettingsSection
						id="settings-environment"
						heading-id="settings-environment-title"
						:title="t('Environment')"
						:description="t('Credentials and retention for the selected project environment.')"
						data-settings-region="environment"
						style="--mp-i: 2"
					>
						<template #actions>
							<span
								v-if="otpEnvironment && environmentName"
								class="inline-flex max-w-full min-w-0 items-center gap-1.5 rounded-full border border-primary/25 bg-primary/10 px-2.5 py-0.5 text-xs leading-5 font-medium text-primary"
								data-settings-environment="selected"
							>
								<span class="size-1.5 shrink-0 rounded-full bg-primary" aria-hidden="true"></span>
								<span class="sr-only">{{ t("Selected environment") }}:</span>
								<bdi class="truncate" dir="auto">{{ environmentName }}</bdi>
							</span>
							<span
								v-else-if="!otpEnvironment"
								class="inline-flex items-center gap-1.5 rounded-full border border-dashed border-border px-2.5 py-0.5 text-xs leading-5 font-medium text-muted-foreground"
								data-settings-environment="missing"
							>
								<AlertCircle class="size-4" aria-hidden="true" />
								{{ t("Select an environment") }}
							</span>
						</template>
						<div data-settings-section="credentials">
							<SettingsRow
								:to="environmentSettingsRoute"
								:icon="Key"
								title-tag="h3"
								title-id="settings-credentials-title"
								:title="t('Environment credentials')"
								:description="
									t(
										openWorkspace
											? 'Open workspaces accept captures without issued service credentials.'
											: 'Issue and revoke service credentials for a selected environment.',
									)
								"
								data-settings-item="credentials"
							/>
						</div>
						<div data-settings-section="retention">
							<SettingsRow
								:to="environmentSettingsRoute"
								:icon="History"
								title-tag="h3"
								title-id="settings-retention-title"
								:title="t('Retention and cleanup')"
								:description="
									t('Automatic cleanup keeps environment captures for a chosen retention window.')
								"
								data-settings-item="retention"
							/>
						</div>
						<SettingsOtpRow :environment="otpEnvironment" data-settings-section="otp" />
					</SettingsSection>

					<SettingsSection
						id="settings-appearance"
						heading-id="settings-appearance-title"
						:title="t('Appearance and language')"
						:description="t('Theme and language also remain available from the workspace header.')"
						data-settings-region="appearance"
						data-settings-section="appearance"
						style="--mp-i: 3"
					>
						<div class="divide-y divide-border" data-settings-panel="appearance">
							<div class="flex min-h-[var(--density-row)] flex-wrap items-center gap-x-[var(--density-gap)] gap-y-2 px-4 py-2.5">
								<span
									class="grid size-8 shrink-0 place-items-center rounded-md border border-border bg-background text-primary"
									aria-hidden="true"
								>
									<Contrast class="size-4" aria-hidden="true" />
								</span>
								<label
									for="settings-theme"
									class="m-0 min-w-0 flex-1 text-sm font-medium text-foreground"
								>
									{{ t("Appearance") }}
								</label>
								<NativeSelect
									id="settings-theme"
									v-model="theme"
									:class="['h-8 w-full bg-background sm:w-44', controlBorder]"
									data-settings-control="theme"
								>
									<option v-for="option in themeOptions" :key="option.value" :value="option.value">
										{{ option.label }}
									</option>
								</NativeSelect>
							</div>
							<div class="flex min-h-[var(--density-row)] flex-wrap items-center gap-x-[var(--density-gap)] gap-y-2 px-4 py-2.5">
								<span
									class="grid size-8 shrink-0 place-items-center rounded-md border border-border bg-background text-primary"
									aria-hidden="true"
								>
									<Languages class="size-4" aria-hidden="true" />
								</span>
								<span
									id="settings-language-label"
									class="min-w-0 flex-1 text-sm font-medium text-foreground"
								>
									{{ t("Language") }}
								</span>
								<div
									class="inline-flex w-full items-center gap-0.5 rounded-lg border bg-muted/60 p-0.5 sm:w-auto"
									:class="controlBorder"
									role="group"
									aria-labelledby="settings-language-label"
									data-settings-control="language"
								>
									<Button
										v-for="option in languages"
										:key="option.value"
										type="button"
										variant="ghost"
										size="xs"
										class="h-8 flex-1 rounded-md px-3 text-xs sm:flex-none"
										:class="locale === option.value ? 'bg-background text-foreground shadow-xs hover:bg-background'
												: 'text-muted-foreground hover:bg-transparent hover:text-foreground'
										"
										:aria-pressed="locale === option.value"
										:lang="option.value"
										@click="setLocale(option.value)"
									>
										{{ option.label }}
									</Button>
								</div>
							</div>
						</div>
						<SettingsRow
							:icon="SlidersHorizontal"
							:title="t('MIM DevLab UI settings')"
							:description="t('Web UI preferences, message options, and related local controls.')"
							data-settings-item="ui-settings"
							@click="mailbox.settingsDialogOpen = true"
						/>
					</SettingsSection>

					<SettingsSection
						id="settings-connection"
						heading-id="settings-connection-docs-title"
						:title="t('Connection and documentation')"
						:description="t('Local connection guidance and API documentation for this DevLab workspace.')"
						data-settings-region="connection"
						data-settings-section="connection-docs"
						style="--mp-i: 4"
					>
						<SettingsRow
							:to="{ path: '/settings/projects', hash: '#integration' }"
							:icon="Plug"
							:title="t('Connection guide')"
							:description="t('Connect applications and CI to a project environment.')"
							data-settings-item="integration"
						/>
						<SettingsRow
							:href="resolve('/api/v1/')"
							:icon="BookOpen"
							:title="t('API documentation')"
							:description="t('Open the locally served API docs for this instance.')"
							data-settings-item="api-docs"
							data-settings-docs="local"
						/>
						<details id="settings-email-client-help" class="group/help" data-settings-help="email-client">
							<summary
								class="flex min-h-[var(--density-row)] list-none items-center gap-[var(--density-gap)] px-4 py-2.5 text-foreground transition-colors duration-150 ease-out hover:bg-accent/60 focus-visible:outline-offset-[-3px]! [&::-webkit-details-marker]:hidden"
							>
								<span
									class="grid size-8 shrink-0 place-items-center rounded-md border border-border bg-background text-primary"
									aria-hidden="true"
								>
									<MailOpen class="size-4" aria-hidden="true" />
								</span>
								<span class="min-w-0 flex-1 text-sm leading-5 font-medium">
									{{ t("How to open this email in Outlook or another client") }}
								</span>
								<ChevronDown
									class="size-4 shrink-0 text-muted-foreground transition-transform duration-200 ease-out group-open/help:rotate-180"
									aria-hidden="true"
								/>
							</summary>
							<div class="px-4 pb-4 sm:ps-[3.75rem]">
								<ol role="list" class="m-0 grid list-none gap-2 p-0">
									<li
										v-for="(step, index) in emailClientSteps"
										:key="index"
										class="flex items-start gap-2.5 text-sm leading-5 text-foreground"
									>
										<span
											class="grid size-5 shrink-0 place-items-center rounded-full bg-muted text-[0.6875rem] font-semibold text-muted-foreground tabular-nums"
											aria-hidden="true"
											>{{ index + 1 }}</span
										>
										<span class="min-w-0">{{ step }}</span>
									</li>
								</ol>
								<p
									class="mt-3 mb-0 flex items-start gap-2 text-xs leading-5 text-muted-foreground"
								>
									<Info class="mt-px size-4 shrink-0" aria-hidden="true" />
									<span>{{
										t(
											"The browser preview is not Outlook or Gmail fidelity. Open the .eml in a real client to verify rendering.",
										)
									}}</span>
								</p>
							</div>
						</details>
					</SettingsSection>

					<SettingsSection
						id="settings-tools"
						heading-id="settings-tools-title"
						:title="t('Advanced tools')"
						:description="
							t(
								'HTTP mocks, AI provider admin, audit, and email analysis entry points. Expand only when you need them.',
							)
						"
						data-settings-region="tools"
						data-settings-section="tools"
						style="--mp-i: 5"
					>
						<details class="group/tools" data-settings-disclosure="advanced-tools">
							<summary
								class="flex min-h-[var(--density-row)] list-none items-center gap-[var(--density-gap)] px-4 py-2.5 transition-colors duration-150 ease-out hover:bg-accent/60 focus-visible:outline-offset-[-3px]! [&::-webkit-details-marker]:hidden"
							>
								<span
									class="grid size-8 shrink-0 place-items-center rounded-md border border-border bg-background text-primary"
									aria-hidden="true"
								>
									<SlidersHorizontal class="size-4" aria-hidden="true" />
								</span>
								<span class="min-w-0 flex-1 text-sm font-medium">{{ t("Show advanced tools") }}</span>
								<ChevronDown
									class="size-4 shrink-0 text-muted-foreground transition-transform duration-200 ease-out group-open/tools:rotate-180"
									aria-hidden="true"
								/>
							</summary>
							<div class="grid gap-3 border-t border-border bg-muted/20 px-4 py-4">
								<div class="@container">
									<ul
										role="list"
										class="m-0 grid list-none gap-3 p-0 @xl:grid-cols-2 @3xl:grid-cols-3"
									>
										<li v-for="tool in tools" :key="tool.item" class="min-w-0">
											<SettingsToolCard
												:to="tool.to"
												:icon="tool.icon"
												:title="tool.title"
												:description="tool.description"
												:data-settings-item="tool.item"
												v-bind="tool.attrs"
											/>
										</li>
									</ul>
								</div>
								<AuditLog v-if="canViewAudit" />
								<div
									class="flex items-start gap-2 rounded-md border border-border bg-background px-3 py-2 text-xs leading-5 text-muted-foreground"
								>
									<Languages class="mt-px size-4 shrink-0" aria-hidden="true" />
									<div class="grid gap-0.5">
										<p class="m-0" data-settings-locale="body-localized">
											{{
												t(
													"Advanced tool bodies are localized. Spam or HTML-check finding text from analysis services may remain English.",
												)
											}}
										</p>
										<p class="m-0" data-settings-locale="en-pending">
											{{
												t(
													"Residual English: analysis-service spam rule catalog Name/Description, and caniemail HTML-check dataset finding text.",
												)
											}}
										</p>
									</div>
								</div>
							</div>
						</details>
					</SettingsSection>

					<SettingsSection
						v-if="mailboxAccess"
						id="instance-captures"
						heading-id="instance-captures-title"
						:eyebrow="t('Capture channels')"
						:title="t('Email, SMS and Webhooks')"
						:description="
							t(
								'Open the same Email, SMS, and Webhooks pages as the sidebar. Search, select, and inspect captures for the current project environment.',
							)
						"
						data-settings-section="instance"
						style="--mp-i: 6"
					>
						<div class="@container px-4 py-3">
							<ul role="list" class="m-0 grid list-none gap-2 p-0 @md:grid-cols-3">
								<li v-for="channel in channels" :key="channel.item" class="min-w-0">
									<RouterLink
										:to="channel.to"
										class="mp-card-interactive mp-press group/channel flex items-center gap-2.5 rounded-lg border border-border bg-background px-3 py-2.5 text-sm font-medium text-foreground no-underline hover:bg-accent/50 hover:text-foreground"
										:aria-label="channel.action"
										:data-settings-item="channel.item"
									>
										<component
											:is="channel.icon"
											class="size-4 shrink-0 text-primary"
											aria-hidden="true"
										/>
										<span class="min-w-0 flex-1 truncate">{{ channel.label }}</span>
										<ChevronRight
											class="size-4 shrink-0 text-muted-foreground transition-transform duration-150 ease-out group-hover/channel:translate-x-0.5 rtl:-scale-x-100 rtl:group-hover/channel:-translate-x-0.5"
											aria-hidden="true"
										/>
									</RouterLink>
								</li>
							</ul>
						</div>
					</SettingsSection>
				</div>
			</div>
		</div>
	</AppLayout>
</template>
