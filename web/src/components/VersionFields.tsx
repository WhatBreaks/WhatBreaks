import React from "react";
import type { DeclaredVersions } from "../api/client";
import { versionChoices } from "../utils/versionChoices";

export type DeclaredVersionLookup =
  | { status: "manual" | "loading" | "error" }
  | { status: "ready"; versions: DeclaredVersions };

interface VersionFieldsProps {
  lookup: DeclaredVersionLookup;
  from: string;
  to: string;
  customTarget: boolean;
  onFromChange: (value: string) => void;
  onToChange: (value: string, custom: boolean) => void;
}

export function VersionFields({ lookup, from, to, customTarget, onFromChange, onToChange }: VersionFieldsProps): React.JSX.Element {
  const versions = lookup.status === "ready" ? lookup.versions : undefined;
  const { previouslyDeclared, newerRegistryTags, hasComparableCurrent } = versionChoices(versions);
  const hasChoices = previouslyDeclared.length > 0 || newerRegistryTags.length > 0;
  const showManual = !hasChoices || customTarget || (!hasComparableCurrent && !to);
  const manualId = hasChoices ? "investigate-custom-target-version" : "investigate-to-version";
  const fromHint = versions?.current
    ? `Latest declared image tag: ${versions.current}. You can edit this value.`
    : versions?.reason ?? "Enter the deployed version if you know it.";
  const toHint = lookup.status === "error"
    ? "Could not load declared versions. Enter a target version."
    : lookup.status === "loading"
      ? "Checking declaration history. You can enter a target version now."
      : lookup.status === "ready" && !hasChoices
        ? "No comparable target tags found. Enter a target version."
        : undefined;

  let catalogHint: string | undefined;
  if (versions?.catalog?.status === "not_configured") {
    catalogHint = "Registry tag catalog is not configured.";
  } else if (versions?.catalog?.status === "unavailable") {
    catalogHint = "Registry tag metadata is unavailable.";
  } else if (versions?.catalog?.status === "available" && newerRegistryTags.length === 0) {
    catalogHint = hasComparableCurrent
      ? "No new, comparable registry tags were found."
      : "A comparable current declaration is needed to identify newer registry tags.";
  }
  const describedBy = [
    toHint && "target-version-hint",
    catalogHint && "registry-catalog-hint",
  ].filter(Boolean).join(" ") || undefined;

  return (
    <>
      <div className="form-field">
        <label htmlFor="investigate-from-version">From version</label>
        <input
          id="investigate-from-version"
          className="details-input"
          value={from}
          placeholder="Enter the deployed version"
          aria-describedby="current-version-hint"
          onChange={(event) => onFromChange(event.target.value)}
        />
        <p id="current-version-hint">{fromHint}</p>
      </div>
      <div className="form-field">
        {hasChoices && (
          <>
            <label htmlFor="investigate-to-version">To version</label>
            <select
              id="investigate-to-version"
              className="details-input observed-version-select"
              value={showManual ? "custom" : to}
              aria-describedby={describedBy}
              onChange={(event) => {
                const custom = event.target.value === "custom";
                onToChange(custom ? "" : event.target.value, custom);
              }}
            >
              <option value="">Choose a target version</option>
              {previouslyDeclared.length > 0 && (
                <optgroup label="Previously declared">
                  {previouslyDeclared.map((tag) => <option key={tag} value={tag}>{tag}</option>)}
                </optgroup>
              )}
              {newerRegistryTags.length > 0 && (
                <optgroup label="Newer registry tags">
                  {newerRegistryTags.map((tag) => <option key={tag} value={tag}>{tag}</option>)}
                </optgroup>
              )}
              <option value="custom">Enter a custom version…</option>
            </select>
          </>
        )}
        {showManual && (
          <>
            <label htmlFor={manualId}>{hasChoices ? "Custom target version" : "To version"}</label>
            <input
              id={manualId}
              className="details-input"
              value={to}
              placeholder="Enter the target version"
              aria-describedby={describedBy}
              onChange={(event) => onToChange(event.target.value, true)}
            />
          </>
        )}
        {toHint && <p id="target-version-hint" role="status">{toHint}</p>}
        {catalogHint && <p id="registry-catalog-hint">{catalogHint}</p>}
      </div>
    </>
  );
}
