<script setup>
import { Button } from "@/components/ui/button";
import { t } from "../stores/locale";
</script>

<template>
	<main class="devlab-not-found" aria-labelledby="not-found-title">
		<div class="devlab-not-found-panel">
			<RouterLink to="/projects" class="devlab-not-found-brand">
				<i class="bi bi-funnel-fill" aria-hidden="true"></i>
				<span>MIM DevLab</span>
			</RouterLink>
			<h1 id="not-found-title">{{ t("Page not found") }}</h1>
			<p>{{ t("Click here to continue") }}</p>
			<Button as="a" href="/projects" size="default">{{ t("Back to projects") }}</Button>
		</div>
	</main>
</template>
