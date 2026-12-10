import type { ResourceIdentity, VersionTransition } from "../types";
import { parseProviderID, sameResourceIdentity } from "./resource";

export function validateVersionTransition(
  choice: string,
  resource: ResourceIdentity | undefined,
  target: ResourceIdentity | null,
  fromVersion: string,
  toVersion: string,
): { transition?: VersionTransition; error?: string } {
  const from_version = fromVersion.trim();
  const to_version = toVersion.trim();

  if (!choice && !from_version && !to_version) return {};
  if (!choice) return { error: "Select a component from the resource graph." };
  if (choice === "other") return { error: "Only components in the resource graph can be analyzed." };

  const component = resource && parseProviderID(resource.provider_id).name;
  if (!component) return { error: "Select a component from the current resource graph." };
  if (!sameResourceIdentity(resource, target)) {
    return { error: "Select the component as the target resource to analyze its upgrade." };
  }
  if (!from_version || !to_version) {
    return { error: "Enter both the current and target versions to analyze this upgrade." };
  }

  return { transition: { component, from_version, to_version } };
}
