import type { DeclaredVersions } from "../api/client";

const maxVersionPart = 18446744073709551615n;

// Match the compatibility evaluator's unsigned dotted numeric ordering.
function parseVersionTag(tag: string): bigint[] | undefined {
  if (tag.length > 128 || tag.trim() !== tag || !/^[vV]?[0-9]+(?:\.[0-9]+)*$/.test(tag)) return;
  const parts = tag.replace(/^[vV]/, "").split(".").map((part) => BigInt(part));
  if (parts.some((part) => part > maxVersionPart)) return;
  while (parts.length > 1 && parts.at(-1) === 0n) parts.pop();
  return parts;
}

function compareVersions(left: bigint[], right: bigint[]): number {
  for (let i = 0; i < Math.max(left.length, right.length); i += 1) {
    const a = left[i] ?? 0n;
    const b = right[i] ?? 0n;
    if (a !== b) return a > b ? 1 : -1;
  }
  return 0;
}

export function versionChoices(versions: DeclaredVersions | undefined) {
  const current = parseVersionTag(versions?.current ?? "");
  const seen = new Set<string>();
  if (current) seen.add(current.join("."));

  const collect = (tags: string[], minimum?: bigint[]) => {
    const choices: { tag: string; parts: bigint[] }[] = [];
    for (const tag of tags) {
      const parts = parseVersionTag(tag);
      if (!parts || (minimum && compareVersions(parts, minimum) <= 0)) continue;
      const key = parts.join(".");
      if (seen.has(key)) continue;
      seen.add(key);
      choices.push({ tag, parts });
    }
    return choices.sort((a, b) => compareVersions(b.parts, a.parts)).map(({ tag }) => tag);
  };

  // Keep the spelling from declaration history when a catalog tag is numerically equivalent.
  const previouslyDeclared = collect(versions?.observed ?? []);
  const newerRegistryTags = current && versions?.catalog?.status === "available"
    ? collect(versions.catalog.tags, current)
    : [];

  return { previouslyDeclared, newerRegistryTags, hasComparableCurrent: current !== undefined };
}
