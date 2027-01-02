// The one extension the Pi driver loads (extension.go; NOTES.md, "Order of
// concurrent calls"). It registers Pi's bash, write and edit tools again, made
// by Pi's own factories with what Pi gives them, and adds executionMode
// "sequential": a reply that calls one of them runs its calls one after
// another. Nothing else about the tools changes.
import {
	createBashToolDefinition,
	createEditToolDefinition,
	createWriteToolDefinition,
	SettingsManager,
} from "@earendil-works/pi-coding-agent";

export default function (pi) {
	// At session_start: pi.getSettings() is not available while loading.
	pi.on("session_start", (_event, ctx) => {
		// Pi builds its own bash tool with these two settings (the
		// package's dist/core/agent-session.js, _buildRuntime); a tool made
		// without them would ignore them.
		const settings = SettingsManager.inMemory(pi.getSettings());
		const bash = createBashToolDefinition(ctx.cwd, {
			commandPrefix: settings.getShellCommandPrefix(),
			shellPath: settings.getShellPath(),
		});
		for (const tool of [bash, createEditToolDefinition(ctx.cwd), createWriteToolDefinition(ctx.cwd)]) {
			pi.registerTool({ ...tool, executionMode: "sequential" });
		}
	});
}
