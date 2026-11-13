export function exactTagTerm(tag) {
	return `tag-exact:${JSON.stringify(tag)}`;
}

export function tagSearchRoute(tag, limit, defaultLimit) {
	const params = new URLSearchParams({ q: exactTagTerm(tag) });
	if (limit !== defaultLimit) params.set("limit", String(limit));
	return `/search?${params.toString()}`;
}
