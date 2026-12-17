import React from "react";
import type { DeclaredVersions } from "../api/client";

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
  const history = versions?.observed ?? [];
  const hasChoices = history.length > 0;
  const showManual = !hasChoices || customTarget || (!versions?.current && !to);
  const manualId = hasChoices ? "investigate-custom-target-version" : "investigate-to-version";
  const fromHint = versions?.current
    ? `Latest declared image tag: ${versions.current}. You can edit this value.`
    : versions?.reason ?? "Enter the deployed version if you know it.";
  const toHint = lookup.status === "error"
    ? "Could not load declared versions. Enter a target version."
    : lookup.status === "loading"
      ? "Checking declaration history. You can enter a target version now."
      : lookup.status === "ready" && !hasChoices
        ? "No other declared versions found. Enter a target version."
        : undefined;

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
              onChange={(event) => {
                const custom = event.target.value === "custom";
                onToChange(custom ? "" : event.target.value, custom);
              }}
            >
              <option value="">Choose a target version</option>
              <optgroup label="Previously declared">
                {history.map((tag) => <option key={tag} value={tag}>{tag}</option>)}
              </optgroup>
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
              aria-describedby={toHint ? "target-version-hint" : undefined}
              onChange={(event) => onToChange(event.target.value, true)}
            />
          </>
        )}
        {toHint && <p id="target-version-hint" role="status">{toHint}</p>}
      </div>
    </>
  );
}
