import { spawnSync } from "node:child_process";
import { chmodSync, existsSync, readFileSync, statSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { resolveVersion, versionSource } from "./version.ts";

/**
 * Stamped build wrapper. Writes the git-derived version into
 * version_generated.blood, runs `blood build` with the remaining CLI
 * arguments, then restores the placeholder so the checkout stays clean.
 *
 * Usage: bun scripts/build.ts [--release] [-o OUT] [--target TRIPLE] ...
 */
const root = process.cwd();
const generated = join(root, "version_generated.blood");
const original = existsSync(generated) ? readFileSync(generated, "utf8") : null;
if (original === null) {
  console.error(`missing ${generated}`);
  process.exit(1);
}

const version = resolveVersion({ cwd: root });
const args = process.argv.slice(2);

function restore(): void {
  writeFileSync(generated, original as string);
}

let status = 1;
try {
  writeFileSync(generated, versionSource(version));
  const result = spawnSync("blood", ["build", ...args], {
    cwd: root,
    stdio: "inherit",
  });
  if (result.error !== undefined) {
    console.error(`build: could not run blood: ${result.error.message}`);
  } else {
    status = result.status ?? 1;
  }
} finally {
  restore();
}

if (status === 0) {
  // Keep a freshly created output runnable on Unix even if the compiler
  // produced it with restrictive permissions.
  const outFlag = args.findIndex((a) => a === "-o" || a === "--output");
  const out = outFlag >= 0 ? args[outFlag + 1] : undefined;
  if (out !== undefined && existsSync(out)) {
    const mode = statSync(out).mode;
    chmodSync(out, mode | 0o111);
  }
}

process.exit(status);
