import type { ResourceIdentity, VersionTransition } from "../types";
import { parseProviderID } from "./resource";

export function validateVersionTransition(
  choice: string,
  resource: ResourceIdentity | undefined,
  otherComponent: string,
  fromVersion: string,
  toVersion: string,
): { transition?: VersionTransition; error?: string } {
  const from_version = fromVersion.trim();
  const to_version = toVersion.trim();

  if (!choice && !from_version && !to_version) return {};
  if (!choice) return { error: "Select a component or choose Other to enter a name." };

  const component = choice === "other"
    ? otherComponent.trim()
    : resource && parseProviderID(resource.provider_id).name;
  if (!component) {
    return {
      error: choice === "other"
        ? "Enter a component name."
        : "Select a component from the current resource graph.",
    };
  }
  if (!from_version || !to_version) {
    return { error: "Enter both the current and target versions to analyze this upgrade." };
  }

  return { transition: { component, from_version, to_version } };
}
