import { execSync } from "node:child_process";

/**
 * Creates the annotated tag vX.Y.Z for the current checkout.
 * Run: bun scripts/tag.ts
 *
 * Idempotent: if vX.Y.Z already points at HEAD, do nothing (exit 0).
 * If it points at a different commit, fail loudly (exit 1).
 * Otherwise create the annotated tag and push it to origin.
 */

function git(args: string): string {
  return execSync(`git ${args}`, { encoding: "utf8", stdio: ["ignore", "pipe", "pipe"] }).trim();
}

export type TagDecision =
  | { action: "created"; tag: string }
  | { action: "exists"; tag: string }
  | { action: "conflict"; tag: string; existingCommit: string; headCommit: string };

/** Pure idempotency decision, unit-testable without a real repo. */
export function decideTagAction(
  tag: string,
  headCommit: string,
  existingCommit: string | null,
): TagDecision {
  if (existingCommit === null) return { action: "created", tag };
  if (existingCommit === headCommit) return { action: "exists", tag };
  return { action: "conflict", tag, existingCommit, headCommit };
}

export function resolveTagTarget(tag: string): string | null {
  try {
    return git(`rev-list -n 1 ${tag}`);
  } catch {
    return null;
  }
}

function main(): void {
  const version = execSync("bun scripts/version.ts", { encoding: "utf8" }).trim();
  if (!/^\d+\.\d+\.\d+$/.test(version)) {
    console.error(`Computed version "${version}" is not MAJOR.MINOR.PATCH`);
    process.exit(1);
  }
  const tag = `v${version}`;
  const head = git("rev-parse HEAD");
  const existing = resolveTagTarget(tag);
  const decision = decideTagAction(tag, head, existing);
  if (decision.action === "exists") {
    console.log(`${tag} already exists on ${head}; nothing to do`);
    return;
  }
  if (decision.action === "conflict") {
    console.error(
      `${tag} already exists on ${decision.existingCommit}, not on HEAD ${decision.headCommit}; refusing to move it`,
    );
    process.exit(1);
  }
  execSync(`git tag -a ${tag} -m "${tag}"`, { stdio: "inherit" });
  execSync(`git push origin ${tag}`, { stdio: "inherit" });
  console.log(`Created and pushed ${tag}`);
}

const invokedAsScript = process.argv[1] !== undefined && process.argv[1].endsWith("tag.ts");
if (invokedAsScript) {
  main();
}
