import { existsSync, readFileSync, readdirSync, statSync } from "node:fs";
import { execSync } from "node:child_process";
import { join } from "node:path";

/**
 * Version calculation per AGENTS.md "Versioning (hard rule)".
 *
 * The one checked-in version file is VERSION (MAJOR_MINOR, BASELINE_COMMIT,
 * STARTING_PATCH). PATCH is calculated from git, never hand-bumped:
 * PATCH(c) = startingPatch + count(c) - count(B), with count(c) the
 * first-parent commit count of c. This repo's default branch is `main`.
 *
 * "Am I on main?" is decided from history, never the branch name:
 * GitHub Actions checks out a detached HEAD with no branch name, so HEAD
 * counts as on main when it is on the first-parent chain of
 * origin/main; otherwise it is a side branch (or PR merge ref) and the
 * version is the landing version (first-parent count of the merge-base
 * with origin/main, plus 1).
 *
 * Run: bun scripts/version.ts [--check]
 *   default (no args) prints the app version for the current checkout.
 *   --check validates format, hardcoded version strings in the Go code,
 *   and (on PR events) that a MAJOR.MINOR/baseline change declares
 *   a deliberate `version-bump`.
 */

export interface VersionBaselineInfo {
  /** MAJOR.MINOR line, e.g. "0.1" (from VERSION). */
  majorMinor: string;
  /** Baseline commit SHA where the MAJOR.MINOR line started. */
  baselineCommit: string;
  /** PATCH value of the baseline commit. */
  startingPatch: number;
}

export interface ResolveOptions {
  commit?: string;
  mainRef?: string;
  cwd?: string;
}

const VERSION_RE = /^\d+\.\d+\.\d+$/;
const MAJOR_MINOR_RE = /^\d+\.\d+$/;
const KNOWN_BASELINE_KEYS = new Set(["MAJOR_MINOR", "BASELINE_COMMIT", "STARTING_PATCH"]);

export function isValidVersion(version: string): boolean {
  return VERSION_RE.test(version);
}

export function parseMajorMinor(version: string): string {
  if (!isValidVersion(version)) {
    throw new Error(`Invalid version "${version}": expected MAJOR.MINOR.PATCH`);
  }
  const parts = version.split(".");
  return `${parts[0]}.${parts[1]}`;
}

export function computePatch(startingPatch: number, countC: number, countB: number): number {
  return startingPatch + countC - countB;
}

export function computeVersion(majorMinor: string, startingPatch: number, countC: number, countB: number): string {
  const patch = computePatch(startingPatch, countC, countB);
  return `${majorMinor}.${patch}`;
}

/** PATCH the side branch will have when it lands: merge-base count + 1. */
export function computeLandingPatch(startingPatch: number, countMergeBase: number, countB: number): number {
  return computePatch(startingPatch, countMergeBase + 1, countB);
}

function git(args: string, cwd?: string): string {
  return execSync(`git ${args}`, { encoding: "utf8", cwd, stdio: ["ignore", "pipe", "pipe"] }).trim();
}

export function firstParentCount(commit: string, cwd?: string): number {
  const out = git(`rev-list --first-parent --count ${commit}`, cwd);
  const n = Number(out);
  if (!Number.isInteger(n) || n < 0) {
    throw new Error(`Unexpected first-parent count for ${commit}: "${out}"`);
  }
  return n;
}

export function mergeBase(a: string, b: string, cwd?: string): string {
  return git(`merge-base ${a} ${b}`, cwd);
}

export function getCurrentBranch(cwd?: string): string {
  try {
    return git("rev-parse --abbrev-ref HEAD", cwd);
  } catch {
    return "HEAD";
  }
}

/**
 * True when the commit sits on the first-parent chain of the default
 * branch (`git rev-list --first-parent <mainRef>`), regardless of the
 * checked-out branch name. GitHub Actions `actions/checkout` always
 * leaves HEAD detached, so the branch name cannot decide this.
 */
export function isCommitOnMainChain(opts: ResolveOptions = {}): boolean {
  const commit = opts.commit ?? "HEAD";
  const mainRef = opts.mainRef ?? resolveMainRef(opts.cwd);
  let commitSha: string;
  try {
    commitSha = git(`rev-parse ${commit}`, opts.cwd);
  } catch {
    return false;
  }
  let chain: string;
  try {
    chain = git(`rev-list --first-parent ${mainRef}`, opts.cwd);
  } catch {
    return false;
  }
  return chain.split("\n").some((line) => line.trim() === commitSha);
}

/** Prefer origin/main, fall back to local main. */
export function resolveMainRef(cwd?: string): string {
  for (const ref of ["origin/main", "main"]) {
    try {
      git(`rev-parse --verify ${ref}`, cwd);
      return ref;
    } catch {
      continue;
    }
  }
  return "main";
}

/** Parse KEY=value lines from a VERSION file body (comments with # allowed). */
export function parseVersionFile(text: string): Map<string, string> {
  const out = new Map<string, string>();
  for (const rawLine of text.split("\n")) {
    const line = rawLine.trim();
    if (line === "" || line.startsWith("#")) continue;
    const eq = line.indexOf("=");
    if (eq === -1) throw new Error(`VERSION line is not KEY=value: "${line}"`);
    const key = line.slice(0, eq).trim();
    const value = line.slice(eq + 1).trim();
    if (!KNOWN_BASELINE_KEYS.has(key)) throw new Error(`Unknown VERSION key "${key}"`);
    if (out.has(key)) throw new Error(`Duplicate VERSION key "${key}"`);
    out.set(key, value);
  }
  return out;
}

export function readBaseline(cwd?: string): VersionBaselineInfo {
  const root = cwd ?? process.cwd();
  const path = join(root, "VERSION");
  if (!existsSync(path)) {
    throw new Error("VERSION file is missing");
  }
  const map = parseVersionFile(readFileSync(path, "utf8"));
  const majorMinor = map.get("MAJOR_MINOR");
  const baselineCommit = map.get("BASELINE_COMMIT");
  const startingPatchRaw = map.get("STARTING_PATCH");
  if (majorMinor === undefined || !MAJOR_MINOR_RE.test(majorMinor)) {
    throw new Error(`VERSION MAJOR_MINOR must be MAJOR.MINOR, got "${String(majorMinor)}"`);
  }
  if (baselineCommit === undefined || !/^[0-9a-f]{40}$/.test(baselineCommit)) {
    throw new Error(`VERSION BASELINE_COMMIT must be a full commit SHA, got "${String(baselineCommit)}"`);
  }
  const startingPatch = Number(startingPatchRaw);
  if (!Number.isInteger(startingPatch) || startingPatch < 0) {
    throw new Error(`VERSION STARTING_PATCH must be a non-negative integer, got "${String(startingPatchRaw)}"`);
  }
  return { majorMinor, baselineCommit, startingPatch };
}

/** Version of the given commit itself (correct when on main). */
export function resolveHeadVersion(opts: ResolveOptions = {}): string {
  const info = readBaseline(opts.cwd);
  const countB = firstParentCount(info.baselineCommit, opts.cwd);
  const countC = firstParentCount(opts.commit ?? "HEAD", opts.cwd);
  return computeVersion(info.majorMinor, info.startingPatch, countC, countB);
}

/** Version the current HEAD will have once merged onto main. */
export function resolveLandingVersion(opts: ResolveOptions = {}): string {
  const info = readBaseline(opts.cwd);
  const countB = firstParentCount(info.baselineCommit, opts.cwd);
  const mainRef = opts.mainRef ?? resolveMainRef(opts.cwd);
  const base = mergeBase(opts.commit ?? "HEAD", mainRef, opts.cwd);
  const countBase = firstParentCount(base, opts.cwd);
  const patch = computeLandingPatch(info.startingPatch, countBase, countB);
  return `${info.majorMinor}.${patch}`;
}

/**
 * App version for the current checkout: HEAD's version when HEAD is on
 * the default branch's first-parent chain, otherwise the landing
 * version (merge-base + 1) for a side branch (see rule point 2).
 * Branch names are not used: checkout is detached in CI.
 */
export function resolveVersion(opts: ResolveOptions = {}): string {
  const mainRef = opts.mainRef ?? resolveMainRef(opts.cwd);
  const commit = opts.commit ?? "HEAD";
  if (commit !== "HEAD") {
    return resolveHeadVersion({ ...opts, mainRef, commit });
  }
  if (isCommitOnMainChain({ commit, mainRef, cwd: opts.cwd })) {
    return resolveHeadVersion({ ...opts, mainRef, commit });
  }
  return resolveLandingVersion({ ...opts, mainRef, commit });
}

/** Alias kept for parity with the pilot (build hook name). */
export function getAppVersion(): string {
  return resolveVersion();
}

/** Blood source for `version_generated.blood` written by scripts/build.ts. */
export function versionSource(version: string): string {
  if (!isValidVersion(version)) {
    throw new Error(`Invalid version "${version}": expected MAJOR.MINOR.PATCH`);
  }
  return [
    "namespace gcli",
    "",
    "/// Generated by scripts/build.ts immediately before a build. Do not edit.",
    `pub const BAKED_VERSION: str = "${version}"`,
    "",
  ].join("\n");
}

const VERSION_LITERAL_RE = /(?<![\d.])(\d+\.\d+\.\d+)(?![\d.])/;

/**
 * Find checked-in Blood source files (excluding tests and the generated
 * version file) that contain a hardcoded "X.Y.Z" version literal.
 */
export function findHardcodedVersionStrings(cwd?: string): string[] {
  const root = cwd ?? process.cwd();
  const hits: string[] = [];
  const skipDirs = new Set([".git", "node_modules", "scripts", ".github", ".blood"]);
  const walk = (dir: string): void => {
    for (const entry of readdirSync(dir)) {
      const full = join(dir, entry);
      const st = statSync(full);
      if (st.isDirectory()) {
        if (skipDirs.has(entry)) continue;
        walk(full);
      } else if (
        full.endsWith(".blood") &&
        !full.endsWith("_tests.blood") &&
        !full.endsWith("version_generated.blood") &&
        entry !== "package.blood"
      ) {
        if (VERSION_LITERAL_RE.test(readFileSync(full, "utf8"))) hits.push(full);
      }
    }
  };
  walk(root);
  return hits.sort();
}

/** Version reported by the built `gcli` binary (building it if absent). */
export function builtBinaryVersion(cwd?: string): string | null {
  const root = cwd ?? process.cwd();
  const binary = process.env["GCLI_BIN"] ?? join(root, "gcli");
  if (!existsSync(binary)) {
    try {
      execSync("bun scripts/build.ts -o gcli", { cwd: root, stdio: ["ignore", "pipe", "pipe"] });
    } catch {
      return null;
    }
  }
  if (!existsSync(binary)) return null;
  try {
    return execSync(`${binary} --version`, {
      encoding: "utf8",
      cwd: process.platform === "win32" ? root : "/",
      stdio: ["ignore", "pipe", "pipe"],
    }).trim();
  } catch {
    return null;
  }
}

/** Read a VERSION file at a git ref; returns null when absent (pre-baseline). */
export function readBaselineAtRef(ref: string, cwd?: string): VersionBaselineInfo | null {
  let text: string;
  try {
    text = execSync(`git show ${ref}:VERSION`, { encoding: "utf8", cwd, stdio: ["ignore", "pipe", "pipe"] });
  } catch {
    return null;
  }
  const map = parseVersionFile(text);
  const majorMinor = map.get("MAJOR_MINOR");
  const baselineCommit = map.get("BASELINE_COMMIT");
  const startingPatch = Number(map.get("STARTING_PATCH"));
  if (
    majorMinor === undefined ||
    !MAJOR_MINOR_RE.test(majorMinor) ||
    baselineCommit === undefined ||
    !Number.isInteger(startingPatch) ||
    startingPatch < 0
  ) {
    throw new Error(`VERSION at ${ref} is malformed`);
  }
  return { majorMinor, baselineCommit, startingPatch };
}

export function checkIntentionalBump(input: {
  baseRef: string;
  labels: string[];
  body: string;
  cwd?: string;
}): { changed: boolean; declared: boolean } {
  const cwd = input.cwd;
  const base = readBaselineAtRef(input.baseRef, cwd);
  if (base === null) {
    // Establishing the first baseline (base has no VERSION) is setup, not a bump.
    return { changed: false, declared: true };
  }
  const head = readBaseline(cwd);
  const changed = base.majorMinor !== head.majorMinor || base.baselineCommit !== head.baselineCommit || base.startingPatch !== head.startingPatch;
  if (!changed) return { changed: false, declared: true };
  const hasLabel = input.labels.some((label) => label.toLowerCase() === "version-bump");
  const bodyDeclares = /version-bump/i.test(input.body);
  return { changed: true, declared: hasLabel || bodyDeclares };
}

export function isShallow(cwd?: string): boolean {
  try {
    return git("rev-parse --is-shallow-repository", cwd) === "true";
  } catch {
    return true;
  }
}

function main(): void {
  const args = process.argv.slice(2);
  const cmd = args.find((a) => !a.startsWith("-"));
  const hasCheck = args.includes("--check");
  if (cmd === undefined && args.includes("--print")) {
    console.log(resolveVersion());
    return;
  }
  if (hasCheck) {
    // Strict unlike the app: bad or shallow history fails loudly here.
    if (isShallow()) {
      console.error("Shallow clone: full history required (fetch-depth: 0)");
      process.exit(1);
    }
    const mainRef = resolveMainRef();
    try {
      git(`rev-parse --verify ${mainRef}`);
    } catch {
      console.error(`Default-branch ref not found (looked for origin/main, then main)`);
      process.exit(1);
    }
    const version = resolveVersion();
    if (!isValidVersion(version)) {
      console.error(`Computed version "${version}" is not MAJOR.MINOR.PATCH`);
      process.exit(1);
    }
    const info = readBaseline();
    if (!version.startsWith(`${info.majorMinor}.`)) {
      console.error(`Computed version "${version}" does not start with MAJOR.MINOR "${info.majorMinor}" from VERSION`);
      process.exit(1);
    }
    // The baseline commit must still exist and be countable.
    const countB = firstParentCount(info.baselineCommit);
    if (countB < 1) {
      console.error(`Baseline commit ${info.baselineCommit} is unreachable`);
      process.exit(1);
    }
    const hardcoded = findHardcodedVersionStrings();
    if (hardcoded.length > 0) {
      console.error(`Hardcoded version strings found (use the computed version): ${hardcoded.join(", ")}`);
      process.exit(1);
    }
    if (args.includes("--check-built")) {
      const built = builtBinaryVersion();
      if (built === null) {
        console.error("No built gcli binary found for --check-built");
        process.exit(1);
      }
      if (built !== version) {
        console.error(`Built binary reports "${built}", computed version is "${version}"`);
        process.exit(1);
      }
    }
    const eventName = process.env["GITHUB_EVENT_NAME"] ?? "";
    const baseRefFlag = args.find((a) => a.startsWith("--base-ref="));
    const baseRef = baseRefFlag ? baseRefFlag.slice("--base-ref=".length) : (process.env["BASE_REF"] ?? "origin/main");
    const isPR = eventName === "pull_request" || baseRefFlag !== undefined;
    if (isPR) {
      let labels: string[] = [];
      try {
        labels = JSON.parse(process.env["PR_LABELS"] ?? "[]") as string[];
      } catch {
        labels = [];
      }
      const body = process.env["PR_BODY"] ?? "";
      const result = checkIntentionalBump({ baseRef, labels, body });
      if (result.changed && !result.declared) {
        console.error(
          `MAJOR.MINOR or baseline changed vs ${baseRef} without a deliberate bump (add the "version-bump" label or mention version-bump in the PR body)`,
        );
        process.exit(1);
      }
    }
    console.log(version);
    return;
  }
  // Default: print the app version.
  console.log(resolveVersion());
}

const invokedAsScript = process.argv[1] !== undefined && process.argv[1].endsWith("version.ts");
if (invokedAsScript) {
  main();
}
