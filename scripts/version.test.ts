import { describe, expect, it } from "bun:test";
import { execSync } from "node:child_process";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import {
  computeLandingPatch,
  computePatch,
  computeVersion,
  firstParentCount,
  isCommitOnMainChain,
  isValidVersion,
  parseMajorMinor,
  parseVersionFile,
  readBaseline,
  readBaselineAtRef,
  resolveHeadVersion,
  resolveLandingVersion,
  resolveVersion,
  versionSource,
} from "./version";
import { decideTagAction, gitIdentityToSet } from "./tag";

describe("version format", () => {
  it("accepts only MAJOR.MINOR.PATCH", () => {
    expect(isValidVersion("0.1.14")).toBe(true);
    expect(isValidVersion("1.0.0")).toBe(true);
    expect(isValidVersion("0.1")).toBe(false);
    expect(isValidVersion("1.0")).toBe(false);
    expect(isValidVersion("v0.1.14")).toBe(false);
    expect(isValidVersion("0.1.14-foo")).toBe(false);
  });

  it("extracts MAJOR.MINOR for the checked-in line", () => {
    expect(parseMajorMinor("0.1.0")).toBe("0.1");
    expect(parseMajorMinor("1.2.62")).toBe("1.2");
  });

  it("rejects a version without PATCH", () => {
    expect(() => parseMajorMinor("1.0")).toThrow();
  });
});

describe("VERSION file parsing", () => {
  it("parses comments and KEY=value lines", () => {
    const map = parseVersionFile("# comment\nMAJOR_MINOR=0.1\nBASELINE_COMMIT=abc\nSTARTING_PATCH=1\n");
    expect(map.get("MAJOR_MINOR")).toBe("0.1");
    expect(map.get("STARTING_PATCH")).toBe("1");
  });

  it("rejects unknown keys and duplicates", () => {
    expect(() => parseVersionFile("PATCH=3\n")).toThrow();
    expect(() => parseVersionFile("MAJOR_MINOR=0.1\nMAJOR_MINOR=0.2\n")).toThrow();
    expect(() => parseVersionFile("not-a-kv-line\n")).toThrow();
  });
});

describe("version calculation", () => {
  it("gives the root commit the starting PATCH", () => {
    // count(root) == count(B), so PATCH == starting PATCH.
    expect(computePatch(1, 1, 1)).toBe(1);
    expect(computeVersion("0.1", 1, 1, 1)).toBe("0.1.1");
  });

  it("climbs one PATCH per first-parent commit on main", () => {
    expect(computePatch(1, 11, 1)).toBe(11);
    expect(computeVersion("0.1", 1, 11, 1)).toBe("0.1.11");
    expect(computeVersion("0.1", 1, 12, 1)).toBe("0.1.12");
  });

  it("never resets PATCH within the same MAJOR.MINOR line", () => {
    expect(computePatch(1, 2, 1)).toBe(2);
    expect(computePatch(1, 100, 1)).toBe(100);
  });

  it("landing version is merge-base count plus one", () => {
    // Side-branch commits do not count until they land: even a branch
    // with several commits only advances PATCH by one on arrival.
    // Here the merge-base is the main tip (11), so landing is 12.
    expect(computeLandingPatch(1, 11, 1)).toBe(12);
    expect(computeLandingPatch(1, 1, 1)).toBe(2);
  });

  it("respects a non-1 starting PATCH after a deliberate bump", () => {
    // New baseline at count 14 with starting PATCH 0: that commit is 1.0.0.
    expect(computeVersion("1.0", 0, 14, 14)).toBe("1.0.0");
    expect(computeVersion("1.0", 0, 15, 14)).toBe("1.0.1");
  });
});

describe("version calculation in this repo", () => {
  it("reads the checked-in baseline from VERSION", () => {
    const info = readBaseline();
    expect(info.majorMinor).toBe("0.1");
    expect(info.startingPatch).toBe(1);
    expect(info.baselineCommit).toMatch(/^[0-9a-f]{40}$/);
  });

  it("gives the root commit MAJOR.MINOR.1", () => {
    const info = readBaseline();
    expect(firstParentCount(info.baselineCommit)).toBe(1);
    expect(resolveHeadVersion({ commit: info.baselineCommit })).toBe("0.1.1");
  });

  it("gives main tip its first-parent version", () => {
    const info = readBaseline();
    const countB = firstParentCount(info.baselineCommit);
    const countHead = firstParentCount("origin/main");
    const head = resolveHeadVersion({ commit: "origin/main" });
    expect(isValidVersion(head)).toBe(true);
    expect(head).toBe(computeVersion(info.majorMinor, info.startingPatch, countHead, countB));
  });

  it("gives the side branch the landing version (merge-base plus one)", () => {
    const info = readBaseline();
    const countB = firstParentCount(info.baselineCommit);
    const base = execSync("git merge-base HEAD origin/main", {
      encoding: "utf8",
      stdio: ["ignore", "pipe", "pipe"],
    }).trim();
    const countBase = firstParentCount(base);
    expect(resolveLandingVersion()).toBe(computeVersion(info.majorMinor, info.startingPatch, countBase + 1, countB));
  });

  it("resolves the app version through the same path the build uses", () => {
    const version = resolveVersion();
    expect(isValidVersion(version)).toBe(true);
    expect(version.startsWith("0.1.")).toBe(true);
  });

  it("reads no baseline at refs that predate VERSION", () => {
    // The root commit predates the VERSION file (it was added after the
    // root), so this is setup, not a bump. Anchoring at origin/main
    // would break once this PR lands: post-merge main carries VERSION.
    const root = execSync("git rev-list --max-parents=0 HEAD", { encoding: "utf8" }).trim();
    expect(root).toMatch(/^[0-9a-f]{40}$/);
    expect(readBaselineAtRef(root)).toBeNull();
  });
});

function git(cwd: string, args: string): string {
  return execSync(`git ${args}`, { encoding: "utf8", cwd, stdio: ["ignore", "pipe", "pipe"] }).trim();
}

function commit(cwd: string, name: string, msg: string): void {
  writeFileSync(join(cwd, name), msg);
  git(cwd, "add .");
  git(cwd, `commit -m "${msg}"`);
}

// Main holds root + VERSION (count 2). Baseline is the root.
function setupVersionedRepo(dir: string): string {
  git(dir, "init -b main");
  git(dir, "config user.email test@example.com");
  git(dir, "config user.name Test");
  commit(dir, "a.txt", "root");
  const root = git(dir, "rev-parse HEAD");
  writeFileSync(
    join(dir, "VERSION"),
    `MAJOR_MINOR=0.1\nBASELINE_COMMIT=${root}\nSTARTING_PATCH=1\n`,
  );
  git(dir, "add VERSION");
  git(dir, 'commit -m "version"');
  return root;
}

describe("detached HEAD version", () => {
  it("uses HEAD's version for a detached checkout at the tip of main", () => {
    const dir = mkdtempSync(join(tmpdir(), "gcli-version-"));
    try {
      setupVersionedRepo(dir);
      const tip = git(dir, "rev-parse HEAD");
      git(dir, `checkout --detach ${tip}`);
      expect(isCommitOnMainChain({ cwd: dir, mainRef: "main" })).toBe(true);
      // Count is 2, so PATCH is 2 (not the landing +1 = 3).
      expect(resolveVersion({ cwd: dir, mainRef: "main" })).toBe("0.1.2");
      expect(resolveVersion({ cwd: dir, mainRef: "main" })).toBe(resolveHeadVersion({ cwd: dir, mainRef: "main" }));
    } finally {
      rmSync(dir, { recursive: true, force: true });
    }
  });

  it("uses the landing version for a detached PR merge ref", () => {
    const dir = mkdtempSync(join(tmpdir(), "gcli-version-"));
    try {
      setupVersionedRepo(dir);
      git(dir, "checkout -b feature");
      commit(dir, "b.txt", "feature");
      const featureTip = git(dir, "rev-parse HEAD");
      // Keep main behind and detach at the would-be merge commit.
      git(dir, "checkout --detach main");
      git(dir, `merge --no-ff ${featureTip} -m merge`);
      // The merge commit is not on main's first-parent chain.
      expect(isCommitOnMainChain({ cwd: dir, mainRef: "main" })).toBe(false);
      // Merge-base is the main tip (count 2), so landing is 0.1.3.
      expect(resolveVersion({ cwd: dir, mainRef: "main" })).toBe("0.1.3");
      expect(resolveVersion({ cwd: dir, mainRef: "main" })).toBe(resolveLandingVersion({ cwd: dir, mainRef: "main" }));
    } finally {
      rmSync(dir, { recursive: true, force: true });
    }
  });

  it("uses the landing version for a detached side-branch commit", () => {
    const dir = mkdtempSync(join(tmpdir(), "gcli-version-"));
    try {
      setupVersionedRepo(dir);
      git(dir, "checkout -b feature");
      commit(dir, "b.txt", "feature1");
      commit(dir, "c.txt", "feature2");
      const featureTip = git(dir, "rev-parse HEAD");
      git(dir, `checkout --detach ${featureTip}`);
      expect(isCommitOnMainChain({ cwd: dir, mainRef: "main" })).toBe(false);
      // Two side commits still land as a single +1 from the main tip.
      expect(resolveVersion({ cwd: dir, mainRef: "main" })).toBe("0.1.3");
      expect(resolveVersion({ cwd: dir, mainRef: "main" })).toBe(resolveLandingVersion({ cwd: dir, mainRef: "main" }));
    } finally {
      rmSync(dir, { recursive: true, force: true });
    }
  });
});

describe("first-parent counts in a scratch repo", () => {
  it("ignores side-branch commits until the merge lands", () => {
    const dir = mkdtempSync(join(tmpdir(), "gcli-version-"));
    try {
      git(dir, "init -b main");
      git(dir, "config user.email test@example.com");
      git(dir, "config user.name Test");
      commit(dir, "a.txt", "root");
      const root = git(dir, "rev-parse HEAD");
      expect(firstParentCount(root, dir)).toBe(1);

      // Side branch with two commits.
      git(dir, "checkout -b feature");
      commit(dir, "b.txt", "feature1");
      commit(dir, "c.txt", "feature2");
      const featureTip = git(dir, "rev-parse HEAD");
      expect(firstParentCount(featureTip, dir)).toBe(3);

      git(dir, "checkout main");
      commit(dir, "d.txt", "main1");
      expect(firstParentCount("HEAD", dir)).toBe(2);

      // Merge the feature branch: main's first-parent chain is
      // root -> main1 -> merge, so the count is 3, not 5.
      git(dir, "merge --no-ff feature -m merge");
      const mergeHead = git(dir, "rev-parse HEAD");
      const countAfterMerge = firstParentCount(mergeHead, dir);
      expect(countAfterMerge).toBe(3);
      // Neither feature commit adds a separate PATCH on main.
      expect(computeVersion("0.1", 1, countAfterMerge, 1)).toBe("0.1.3");
    } finally {
      rmSync(dir, { recursive: true, force: true });
    }
  });
});

describe("tag idempotency", () => {
  it("creates when the tag does not exist", () => {
    expect(decideTagAction("v0.1.12", "abc", null)).toEqual({ action: "created", tag: "v0.1.12" });
  });

  it("skips when the tag already points at HEAD", () => {
    expect(decideTagAction("v0.1.12", "abc", "abc")).toEqual({ action: "exists", tag: "v0.1.12" });
  });

  it("refuses to move a tag pointing at a different commit", () => {
    expect(decideTagAction("v0.1.12", "abc", "def")).toEqual({
      action: "conflict",
      tag: "v0.1.12",
      existingCommit: "def",
      headCommit: "abc",
    });
  });

  it("sets a github-actions[bot] identity only for missing entries", () => {
    // A fresh CI runner has neither entry; annotated tags need both.
    expect(gitIdentityToSet(null, null)).toEqual([
      { key: "user.name", value: "github-actions[bot]" },
      { key: "user.email", value: "41898282+github-actions[bot]@users.noreply.github.com" },
    ]);
    expect(gitIdentityToSet("Willy", "  ")).toEqual([
      { key: "user.email", value: "41898282+github-actions[bot]@users.noreply.github.com" },
    ]);
    expect(gitIdentityToSet("Willy", "willy@example.com")).toEqual([]);
  });
});

describe("built product parity", () => {
  const repoRoot = dirname(dirname(fileURLToPath(import.meta.url)));

  // A first Blood build compiles the standard library store; bear with it.
  it("a binary built with the computed version prints it from --version", () => {
    const dir = mkdtempSync(join(tmpdir(), "gcli-build-"));
    try {
      const version = execSync("bun scripts/version.ts", { encoding: "utf8", cwd: repoRoot }).trim();
      expect(isValidVersion(version)).toBe(true);
      const out = join(dir, process.platform === "win32" ? "gcli.exe" : "gcli");
      execSync(`bun scripts/build.ts -o ${out}`, {
        encoding: "utf8",
        cwd: repoRoot,
        stdio: ["ignore", "pipe", "pipe"],
      });
      const printed = execSync(`${out} --version`, { encoding: "utf8" }).trim();
      expect(printed).toBe(version);
    } finally {
      rmSync(dir, { recursive: true, force: true });
    }
  }, 120000);

  it("the version source emits a baked Blood constant", () => {
    const source = versionSource("0.1.12");
    expect(source).toContain("namespace gcli");
    expect(source).toContain('pub const BAKED_VERSION: str = "0.1.12"');
    expect(() => versionSource("0.1")).toThrow();
  });

  it("a plain build without a baked version falls back", () => {
    // fallback_version() in version.blood is exercised by the Blood tests;
    // this checks the checked-in baseline stays the 0.1 line.
    expect(readBaseline().majorMinor).toBe("0.1");
  });
});
