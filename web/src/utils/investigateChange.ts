import type { ChangeType, ProposedChange, VersionTransition } from "../types";

type InvestigateChange =
  | { mode: "resource"; changeType: ChangeType; details: string }
  | { mode: "version"; transition: VersionTransition };

type ImpactChange =
  | { proposed_change: ProposedChange; version_transition?: never }
  | { version_transition: VersionTransition; proposed_change?: never };

export function impactChangePayload(change: InvestigateChange): ImpactChange {
  return change.mode === "version"
    ? { version_transition: change.transition }
    : { proposed_change: { change_type: change.changeType, details: change.details.trim() || undefined } };
}
