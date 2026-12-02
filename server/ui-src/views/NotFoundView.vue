<script setup>
import { Funnel } from "lucide-vue-next";
import { Button } from "@/components/ui/button";
import { t } from "../stores/locale";
</script>

<template>
	<main class="devlab-not-found" aria-labelledby="not-found-title">
		<div class="devlab-not-found-panel">
			<RouterLink to="/projects" class="devlab-not-found-brand">
				<Funnel class="size-5" aria-hidden="true" />
				<span>MIM DevLab</span>
			</RouterLink>
			<h1 id="not-found-title">{{ t("Page not found") }}</h1>
			<p>{{ t("Click here to continue") }}</p>
			<Button as="a" href="/projects" size="default">{{ t("Back to projects") }}</Button>
		</div>
	</main>
</template>
