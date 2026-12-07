// Generated Pi package loader. Pi owns MCP connections and tool exposure.
import { mkdirSync, readFileSync, realpathSync } from "node:fs";
import { dirname, isAbsolute, join, relative, resolve, sep } from "node:path";
import { fileURLToPath } from "node:url";
import { getAgentDir, type ExtensionAPI } from "@earendil-works/pi-coding-agent";

type PortableServer =
	| { type: "streamable-http"; url: string; headers?: Record<string, string> }
	| { type: "stdio"; command: string; args?: string[]; env?: Record<string, string>; cwd?: string };

function readJSON<T>(path: string): T {
	return JSON.parse(readFileSync(path, "utf8"));
}

function inside(base: string, path: string): string {
	const target = realpathSync(resolve(base, path));
	const rel = relative(base, target);
	if (rel === ".." || rel.startsWith(`..${sep}`) || isAbsolute(rel)) {
		throw new Error("MCP command or cwd resolves outside its plugin directory");
	}
	return target;
}

// Portable env and header values are literals after plugin placeholder
// substitution. Escape Pi's own shell-command and environment interpolation.
function literal(value: string): string {
	return value.replace(/\$/g, () => "$$").replace(/^!/, "$!");
}

function literals(values: Record<string, string>): Record<string, string> {
	return Object.fromEntries(Object.entries(values).map(([key, value]) => [key, literal(value)]));
}

export default function (pi: ExtensionAPI) {
	if (typeof pi.registerMcpServer !== "function") {
		throw new Error("This package requires a Pi release with native MCP extension registration");
	}
	const root = realpathSync(dirname(fileURLToPath(import.meta.url)));
	const { mcpServers } = readJSON<{ mcpServers: Record<string, PortableServer> }>(join(root, "mcp.json"));
	const { name: pluginName } = readJSON<{ name: string }>(join(root, "package.json"));

	for (const [name, server] of Object.entries(mcpServers)) {
		if (server.type === "streamable-http") {
			pi.registerMcpServer(name, { type: "http", url: server.url, headers: literals(server.headers ?? {}) });
			continue;
		}
		const dataPath = join(getAgentDir(), "fanout", "plugin-data", pluginName);
		mkdirSync(dataPath, { recursive: true });
		const data = realpathSync(dataPath);
		const expand = (value: string) => value.replace(/\$\{PLUGIN_(ROOT|DATA)\}/g, (_, key) => key === "ROOT" ? root : data);
		const cwd = server.cwd ?? ".";
		const base = cwd === "${PLUGIN_DATA}" || cwd.startsWith("${PLUGIN_DATA}/") ? data : root;
		const env = Object.fromEntries(Object.entries(server.env ?? {}).map(([key, value]) => [key, expand(value)]));
		pi.registerMcpServer(name, {
			type: "stdio",
			command: server.command.startsWith("./") ? inside(root, server.command) : server.command,
			args: server.args?.map(expand),
			cwd: inside(base, expand(cwd)),
			env: literals({ ...env, PLUGIN_ROOT: root, PLUGIN_DATA: data }),
		});
	}
}
