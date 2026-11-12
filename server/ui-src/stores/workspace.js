import { reactive } from "vue";

// In-memory selection is revalidated against the user's current access on every page load.
export const workspaceSelection = reactive({ groupID: "", projectID: "", environmentID: "" });
