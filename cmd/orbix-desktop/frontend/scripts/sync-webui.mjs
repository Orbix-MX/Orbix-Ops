import { cpSync, existsSync, mkdirSync, readdirSync, rmSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const frontendDir = resolve(here, "..");
const srcDist = join(frontendDir, "dist");
const targetDist = resolve(frontendDir, "..", "..", "..", "internal", "webui", "dist");

if (!existsSync(srcDist)) {
  console.error(`sync-webui: source directory not found: ${srcDist}`);
  process.exit(1);
}

mkdirSync(targetDist, { recursive: true });
for (const entry of readdirSync(targetDist)) {
  if (entry === ".gitkeep") continue;
  rmSync(join(targetDist, entry), { recursive: true, force: true });
}

cpSync(srcDist, targetDist, { recursive: true });
console.log(`sync-webui: synced ${srcDist} -> ${targetDist}`);
