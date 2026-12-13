import { execSync } from "node:child_process";

/**
 * Creates the annotated tag vX.Y.Z for the current checkout.
 * Run: bun scripts/tag.ts
 *
 * Idempotent: if vX.Y.Z already points at HEAD, do nothing (exit 0).
 * If it points at a different commit, fail loudly (exit 1).
 * Otherwise create the annotated tag and push it to origin.
 *
 * Annotated-tag creation needs a git identity. A fresh CI runner has
 * none configured, so a missing user.name/user.email is set to the
 * github-actions[bot] identity here (the CI tag job sets the same).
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

export const GIT_BOT_NAME = "github-actions[bot]";
export const GIT_BOT_EMAIL = "41898282+github-actions[bot]@users.noreply.github.com";

/** Pure decision: which identity entries are missing and must be set. */
export function gitIdentityToSet(
  currentName: string | null,
  currentEmail: string | null,
): Array<{ key: string; value: string }> {
  const missing: Array<{ key: string; value: string }> = [];
  if (!currentName?.trim()) missing.push({ key: "user.name", value: GIT_BOT_NAME });
  if (!currentEmail?.trim()) missing.push({ key: "user.email", value: GIT_BOT_EMAIL });
  return missing;
}

/** Set a github-actions[bot] identity for any missing identity entry. */
export function ensureGitIdentity(): void {
  const read = (key: string): string => {
    try {
      return git(`config ${key}`);
    } catch {
      return "";
    }
  };
  for (const { key, value } of gitIdentityToSet(read("user.name"), read("user.email"))) {
    git(`config ${key} '${value}'`);
  }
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
  ensureGitIdentity();
  execSync(`git tag -a ${tag} -m "${tag}"`, { stdio: "inherit" });
  execSync(`git push origin ${tag}`, { stdio: "inherit" });
  console.log(`Created and pushed ${tag}`);
}

const invokedAsScript = process.argv[1] !== undefined && process.argv[1].endsWith("tag.ts");
if (invokedAsScript) {
  main();
}
