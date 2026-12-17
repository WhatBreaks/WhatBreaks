import React, {
  useState,
  useEffect,
  useRef,
  useCallback,
  useMemo,
} from "react";
import {
  Search,
  ChevronDown,
  Trash2,
  Edit3,
  BarChart2,
  RefreshCw,
  Play,
  AlertTriangle,
  GitBranch,
  Database,
  ShieldAlert,
  CheckCircle,
  HelpCircle,
} from "lucide-react";
import type {
  ChangeType,
  ImpactAnswer,
  ImpactRequest,
  ResourceItem,
  DependencyRelationship,
} from "../types";
import { analyzeImpact, listResources, listDependencies, getDeclaredVersions } from "../api/client";
import { VersionFields, type DeclaredVersionLookup } from "./VersionFields";
import { ComponentPicker } from "./ComponentPicker";
import { DependencyGraph } from "./DependencyGraph";
import { VersionCompatibility } from "./ImpactResultView";
import { parseProviderID, resourceKey, sameResourceIdentity } from "../utils/resource";
import { impactChangePayload } from "../utils/investigateChange";
import { validateVersionTransition } from "../utils/versionTransition";

// ── Tab definitions ─────────────────────────────────────────────────────────
type TabId = "impacted" | "paths" | "evidence" | "assumptions" | "limitations" | "diagnostics";

interface Tab {
  id: TabId;
  label: string;
  count?: number;
}

// ── Impacted Resources Table ─────────────────────────────────────────────────
const ImpactedTable: React.FC<{ answer: ImpactAnswer }> = ({ answer }) => {
  if (answer.impacted_resources.length === 0) {
    return (
      <div className="empty-state">
        <CheckCircle size={28} style={{ color: "var(--status-ok)" }} />
        <div className="empty-state-title">Zero Impact Detected</div>
        <div className="empty-state-sub">
          This change has no detectable downstream dependents based on currently discovered relationships.
          Zero impact does not guarantee zero operational risk if unobserved external clients exist.
        </div>
      </div>
    );
  }

  return (
    <div style={{ overflowX: "auto" }}>
      <table className="impact-table">
        <thead>
          <tr>
            <th>Impacted Resource</th>
            <th>Type</th>
            <th>Namespace</th>
            <th>Cluster</th>
            <th>Impact Nature</th>
            <th>Hops</th>
          </tr>
        </thead>
        <tbody>
          {answer.impacted_resources.map((ir, i) => {
            const parsed = parseProviderID(ir.resource.provider_id);
            const reason =
              ir.impact_reason ||
              (ir.impact_type
                ? ir.impact_type.replace(/_/g, " ")
                : `Depth ${ir.depth} dependency`);
            const isDirect = ir.depth === 1;

            return (
              <tr key={i}>
                <td>
                  <div className="cell-resource">
                    <Database size={12} style={{ color: "var(--text-dim)", flexShrink: 0 }} />
                    <span style={{ fontFamily: "var(--font-mono)", fontSize: 12, fontWeight: 500 }}>
                      {parsed.name}
                    </span>
                  </div>
                </td>
                <td className="type-label">{ir.resource.resource_type}</td>
                <td style={{ fontFamily: "var(--font-mono)", fontSize: 11, color: "var(--text-secondary)" }}>
                  {parsed.namespace || "—"}
                </td>
                <td style={{ fontFamily: "var(--font-mono)", fontSize: 11, color: "var(--text-dim)" }}>
                  {parsed.cluster || "—"}
                </td>
                <td style={{ fontSize: 12, color: "var(--text-secondary)" }}>{reason}</td>
                <td>
                  <span className={`risk-badge ${isDirect ? "high" : "medium"}`}>
                    {isDirect ? "DIRECT" : `${ir.depth} HOPS`}
                  </span>
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
};

// ── Dependency Paths Tab ─────────────────────────────────────────────────────
const PathsTab: React.FC<{ answer: ImpactAnswer }> = ({ answer }) => {
  if (!answer.paths || answer.paths.length === 0) {
    return (
      <div className="empty-state">
        <div className="empty-state-title">No dependency paths recorded</div>
        <div className="empty-state-sub">The analysis traversed no multi-hop paths.</div>
      </div>
    );
  }
  return (
    <div className="path-list">
      {answer.paths.map((p, i) => (
        <div key={i} className="path-row">
          <span style={{ color: "var(--text-dim)", minWidth: 20, fontSize: 10 }}>#{i + 1}</span>
          {p.resources.map((res, j) => {
            const parsed = parseProviderID(res.provider_id);
            return (
              <React.Fragment key={j}>
                <span className={`path-node${j === 0 ? " target-node" : ""}`} title={res.provider_id}>
                  {parsed.name}
                </span>
                {j < p.relationships.length && (
                  <>
                    <span style={{ color: "var(--text-dim)", fontSize: 10 }}>→</span>
                    <span className="path-edge">{p.relationships[j].kind}</span>
                    <span style={{ color: "var(--text-dim)", fontSize: 10 }}>→</span>
                  </>
                )}
              </React.Fragment>
            );
          })}
        </div>
      ))}
    </div>
  );
};

// ── Evidence Tab ─────────────────────────────────────────────────────────────
const EvidenceTab: React.FC<{ answer: ImpactAnswer }> = ({ answer }) => {
  if (!answer.evidence || answer.evidence.length === 0) {
    return (
      <div className="empty-state">
        <div className="empty-state-title">No evidence collected</div>
        <div className="empty-state-sub">No observation evidence was attached to this analysis.</div>
      </div>
    );
  }
  return (
    <div className="evidence-list">
      {answer.evidence.map((ev, i) => (
        <div key={i} className="evidence-item">
          <span className="evidence-id" title={ev.id}>{ev.id}</span>
          <span style={{ color: "var(--text-secondary)", fontSize: 11 }}>
            {ev.observation_type}
          </span>
          <span style={{ color: "var(--text-dim)", fontSize: 10 }}>
            {ev.source.provider}/{ev.source.collector}
          </span>
          <span style={{ color: "var(--text-dim)", fontSize: 10, marginLeft: "auto" }}>
            {new Date(ev.observed_at).toLocaleString()}
          </span>
        </div>
      ))}
    </div>
  );
};

// ── Assumptions / Limitations ─────────────────────────────────────────────────
const TextListTab: React.FC<{ items: string[]; emptyMsg: string }> = ({ items, emptyMsg }) => {
  if (items.length === 0) {
    return (
      <div className="empty-state">
        <div className="empty-state-title">{emptyMsg}</div>
      </div>
    );
  }
  return (
    <div className="text-list">
      {items.map((item, i) => (
        <div key={i} className="text-item">{item}</div>
      ))}
    </div>
  );
};

// ── Diagnostics Tab ──────────────────────────────────────────────────────────
const DiagnosticsTab: React.FC<{ diagnostics?: import("../types").DiagnosticItem[] }> = ({ diagnostics }) => {
  if (!diagnostics || diagnostics.length === 0) {
    return (
      <div className="empty-state">
        <div className="empty-state-title">No diagnostics emitted</div>
        <div className="empty-state-sub">Discovery and analysis completed with full confidence.</div>
      </div>
    );
  }
  return (
    <div className="evidence-list">
      {diagnostics.map((diag, i) => (
        <div
          key={i}
          className="evidence-item"
          style={{ flexDirection: "column", alignItems: "flex-start", gap: 4 }}
        >
          <div style={{ display: "flex", alignItems: "center", gap: 8, width: "100%" }}>
            <span
              className={`risk-badge ${
                diag.severity === "ERROR" ? "high" : diag.severity === "WARNING" ? "medium" : "low"
              }`}
              style={{ fontSize: 9 }}
            >
              {diag.severity}
            </span>
            <span style={{ fontFamily: "var(--font-mono)", fontSize: 11, fontWeight: 600 }}>
              {diag.code}
            </span>
            {diag.relevance && (
              <span style={{ fontSize: 10, color: "var(--text-dim)", marginLeft: "auto" }}>
                Relevance: {diag.relevance}
              </span>
            )}
          </div>
          <div style={{ fontSize: 12, color: "var(--text-secondary)" }}>{diag.message}</div>
          {diag.completeness_impact && (
            <div style={{ fontSize: 10, color: "var(--text-dim)", fontStyle: "italic" }}>
              Completeness Impact: {diag.completeness_impact}
            </div>
          )}
        </div>
      ))}
    </div>
  );
};

function matchesResource(resource: ResourceItem, query: string): boolean {
  const search = query.trim().toLowerCase();
  return [resource.provider_id, resource.resource_type, resource.provider]
    .some((value) => value.toLowerCase().includes(search));
}

// ── Main InvestigatePage ──────────────────────────────────────────────────────
export interface InvestigatePageProps {
  workspaceId: string;
  clusterId: string;
  initialResource?: ResourceItem | null;
}

export const InvestigatePage: React.FC<InvestigatePageProps> = ({
  workspaceId,
  clusterId,
  initialResource,
}) => {
  // Resources & Dependencies
  const resourceScope = JSON.stringify([workspaceId, clusterId]);
  const [loadedResourceScope, setLoadedResourceScope] = useState("");
  const [resources, setResources] = useState<ResourceItem[]>([]);
  const [dependencies, setDependencies] = useState<DependencyRelationship[]>([]);
  const [loadingResources, setLoadingResources] = useState(false);
  const [resourceError, setResourceError] = useState<string | null>(null);

  // Resource selector state
  const [searchText, setSearchText] = useState("");
  const [dropdownOpen, setDropdownOpen] = useState(false);
  const [selectedResource, setSelectedResource] = useState<ResourceItem | null>(initialResource ?? null);
  const searchRef = useRef<HTMLInputElement>(null);
  const dropdownRef = useRef<HTMLDivElement>(null);

  // Change form
  const [changeMode, setChangeMode] = useState<"resource" | "version">("resource");
  const [changeType, setChangeType] = useState<ChangeType>("DELETE");
  const [details, setDetails] = useState("");
  const [componentSelection, setComponentSelection] = useState({ choice: "", scope: "" });
  const componentChoice = componentSelection.choice;
  const [otherComponent, setOtherComponent] = useState("");
  const [fromOverride, setFromOverride] = useState<string | null>(null);
  const [toVersion, setToVersion] = useState("");
  const [customTarget, setCustomTarget] = useState(false);
  const [versionLookup, setVersionLookup] = useState<{
    key: string;
    result: DeclaredVersionLookup;
  } | null>(null);
  const [validateTransition, setValidateTransition] = useState(false);

  // Analysis
  const [analyzing, setAnalyzing] = useState(false);
  const analysisRun = useRef(0);
  const [analysisResult, setAnalysisResult] = useState<{ answer: ImpactAnswer; component?: string } | null>(null);
  const answer = analysisResult?.answer ?? null;
  const [analysisError, setAnalysisError] = useState<string | null>(null);
  const [analysisTime, setAnalysisTime] = useState<Date | null>(null);

  // Tabs
  const [activeTab, setActiveTab] = useState<TabId>("impacted");
  // Sync initialResource if prop updates
  useEffect(() => {
    if (initialResource) {
      analysisRun.current += 1;
      setAnalyzing(false);
      setSelectedResource(initialResource);
      setSearchText(initialResource.provider_id);
      setAnalysisResult(null);
      setAnalysisError(null);
    }
  }, [initialResource]);

  // Load resources and dependencies whenever workspaceId or clusterId changes
  useEffect(() => {
    let active = true;
    const load = async () => {
      setLoadingResources(true);
      setResourceError(null);
      try {
        const [res, deps] = await Promise.all([
          listResources(workspaceId, {
            cluster: clusterId || undefined,
          }),
          listDependencies(workspaceId, clusterId || undefined),
        ]);
        if (active) {
          setResources(res.resources);
          setLoadedResourceScope(resourceScope);
          setDependencies(deps.relationships || []);
        }
      } catch (e) {
        if (active) {
          const msg = e instanceof Error ? e.message : "Failed to load resources";
          setResourceError(msg);
          setResources([]);
          setDependencies([]);
        }
      } finally {
        if (active) setLoadingResources(false);
      }
    };
    load();
    return () => {
      active = false;
    };
  }, [workspaceId, clusterId, resourceScope]);

  // Validate selected resource against cluster boundary whenever clusterId changes
  useEffect(() => {
    if (!selectedResource) return;
    const parsed = parseProviderID(selectedResource.provider_id);
    if (clusterId && clusterId !== "all" && parsed.cluster && parsed.cluster !== clusterId) {
      // Invalidate stale selection from a different cluster
      analysisRun.current += 1;
      setAnalyzing(false);
      setSelectedResource(null);
      setSearchText("");
      setAnalysisResult(null);
      setAnalysisError(null);
    }
  }, [clusterId, selectedResource]);

  // Close dropdown on outside click
  useEffect(() => {
    const handler = (e: MouseEvent) => {
      if (
        dropdownRef.current &&
        !dropdownRef.current.contains(e.target as Node) &&
        searchRef.current &&
        !searchRef.current.contains(e.target as Node)
      ) {
        setDropdownOpen(false);
      }
    };
    document.addEventListener("mousedown", handler);
    return () => document.removeEventListener("mousedown", handler);
  }, []);

  const scopedResources = useMemo(() => {
    if (loadedResourceScope !== resourceScope) return [];
    return resources.filter((resource) => {
      const { cluster } = parseProviderID(resource.provider_id);
      return !clusterId || clusterId === "all" || !cluster || cluster === clusterId;
    });
  }, [resources, clusterId, loadedResourceScope, resourceScope]);

  const filteredResources = scopedResources.filter((resource) => matchesResource(resource, searchText));
  const componentResource = componentSelection.scope === resourceScope
    ? scopedResources.find((resource) => resourceKey(resource) === componentChoice)
    : undefined;
  const deployment = changeMode === "version" && componentResource?.provider === "kubernetes" &&
    componentResource.resource_type === "deployment" ? componentResource : undefined;
  const lookupKey = deployment ? JSON.stringify([resourceScope, resourceKey(deployment)]) : "";
  const lookup: DeclaredVersionLookup = deployment
    ? versionLookup?.key === lookupKey ? versionLookup.result : { status: "loading" }
    : { status: "manual" };
  const fromVersion = fromOverride ?? (lookup.status === "ready" ? lookup.versions.current ?? "" : "");

  useEffect(() => {
    if (!deployment) return;
    const controller = new AbortController();
    const loadVersions = async () => {
      try {
        const versions = await getDeclaredVersions(workspaceId, deployment, controller.signal);
        if (!controller.signal.aborted) setVersionLookup({ key: lookupKey, result: { status: "ready", versions } });
      } catch {
        if (!controller.signal.aborted) setVersionLookup({ key: lookupKey, result: { status: "error" } });
      }
    };
    void loadVersions();
    return () => controller.abort();
  }, [deployment, lookupKey, workspaceId]);

  const componentUnavailable = Boolean(componentChoice && componentChoice !== "other" && !componentResource);
  const transitionValidation = changeMode === "version"
    ? validateVersionTransition(componentChoice, componentResource, otherComponent, fromVersion, toVersion)
    : undefined;
  const transitionError = validateTransition || componentUnavailable
    ? transitionValidation?.error
    : undefined;

  const otherComponentInvalid = componentChoice === "other" && validateTransition && !otherComponent.trim();

  const handleSelectChangeType = (ct: ChangeType) => {
    setChangeType(ct);
    analysisRun.current += 1;
    setAnalyzing(false);
    setAnalysisResult(null);
  };

  const handleSelectResource = useCallback((res: ResourceItem) => {
    analysisRun.current += 1;
    setAnalyzing(false);
    setSelectedResource(res);
    setSearchText(res.provider_id);
    setDropdownOpen(false);
    setAnalysisResult(null);
    setAnalysisError(null);
  }, []);

  const handleSelectComponent = (choice: string) => {
    if (choice === componentChoice && componentSelection.scope === resourceScope) return;
    analysisRun.current += 1;
    setAnalyzing(false);
    setAnalysisResult(null);
    setAnalysisError(null);
    setComponentSelection({ choice, scope: resourceScope });
    setOtherComponent("");
    setFromOverride(null);
    setVersionLookup(null);
    setCustomTarget(false);
    setToVersion("");
    setValidateTransition(false);
  };

  const handleAnalyze = async (e: React.FormEvent) => {
    e.preventDefault();
    const transition = transitionValidation?.transition;
    if (transitionValidation) setValidateTransition(true);
    if (changeMode === "version" && !transition) {
      setAnalysisResult(null);
      setAnalysisError(null);
      return;
    }
    if (!selectedResource || analyzing) return;

    setAnalysisError(null);
    const run = ++analysisRun.current;
    setAnalysisResult(null);
    setAnalyzing(true);
    try {
      const req: ImpactRequest = {
        target: {
          provider: selectedResource.provider,
          resource_type: selectedResource.resource_type,
          provider_id: selectedResource.provider_id,
        },
        direction: "incoming",
        max_depth: 3,
        workspace_id: workspaceId,
        ...impactChangePayload(transition
          ? { mode: "version", transition }
          : { mode: "resource", changeType, details }),
      };
      const [result] = await Promise.allSettled([
        analyzeImpact(req),
        new Promise<void>((resolve) => window.setTimeout(resolve, 700)),
      ]);
      if (run !== analysisRun.current) return;
      if (result.status === "rejected") throw result.reason;

      setAnalysisResult({ answer: result.value, component: req.version_transition?.component });
      setAnalysisTime(new Date());
    } catch (err) {
      const msg = err instanceof Error ? err.message : "Analysis failed";
      setAnalysisError(msg);
      setAnalysisResult(null);
    } finally {
      if (run === analysisRun.current) setAnalyzing(false);
    }
  };

  const parsedTarget = selectedResource
    ? parseProviderID(selectedResource.provider_id)
    : null;

  // Tabs for results
  const tabs: Tab[] = answer
    ? [
        { id: "impacted", label: "Impacted Resources", count: answer.impacted_resources.length },
        { id: "paths", label: "Dependency Paths", count: answer.paths?.length ?? 0 },
        { id: "evidence", label: "Evidence", count: answer.evidence?.length ?? 0 },
        { id: "assumptions", label: "Assumptions", count: answer.change_assessment?.assumptions.length ?? 0 },
        { id: "limitations", label: "Limitations", count: answer.change_assessment?.limitations.length ?? 0 },
        ...(answer.diagnostics && answer.diagnostics.length > 0
          ? [{ id: "diagnostics" as TabId, label: "Diagnostics", count: answer.diagnostics.length }]
          : []),
      ]
    : [];

  // Timer for relative time
  const [currentTimestamp, setCurrentTimestamp] = useState(() => Date.now());
  useEffect(() => {
    if (!analysisTime) return;
    const id = setInterval(() => setCurrentTimestamp(Date.now()), 1000);
    return () => clearInterval(id);
  }, [analysisTime]);

  const timeAgo = (d: Date): string => {
    const secs = Math.max(0, Math.floor((currentTimestamp - d.getTime()) / 1000));
    if (secs < 60) return `${secs}s ago`;
    const mins = Math.floor(secs / 60);
    return `${mins}m ${secs % 60}s ago`;
  };

  return (
    <div className="investigate-page">
      {/* ── Heading ── */}
      <h1 className="page-heading">What breaks if I change this resource?</h1>
      <p className="page-subtitle">
        See which resources could be affected by a proposed change.
      </p>

      {/* ── Analysis form ── */}
      <form className="analysis-form" onSubmit={handleAnalyze}>
        {/* 1. Target resource */}
        <div className="form-section">
          <div className="form-section-label">
            1. Target resource
          </div>
          <div className="resource-search-wrap" style={{ position: "relative" }}>
            <Search size={13} className="resource-search-icon" />
            <input
              ref={searchRef}
              type="text"
              className="resource-search-input"
              placeholder={
                clusterId && clusterId !== "all"
                  ? `Search ${clusterId} resources...`
                  : "Search resources (deployment, service, pod...)"
              }
              value={searchText}
              onChange={(e) => {
                setSearchText(e.target.value);
                setDropdownOpen(true);
                if (selectedResource) {
                  analysisRun.current += 1;
                  setAnalyzing(false);
                  setSelectedResource(null);
                  setAnalysisResult(null);
                  setAnalysisError(null);
                }
              }}
              onFocus={() => setDropdownOpen(true)}
              aria-label="Search and select a target resource"
              aria-expanded={dropdownOpen}
              aria-haspopup="listbox"
              autoComplete="off"
            />
            <ChevronDown size={13} className="resource-search-chevron" />

            {/* Dropdown */}
            {dropdownOpen && (
              <div
                ref={dropdownRef}
                className="resource-dropdown"
                role="listbox"
                aria-label="Resource search results"
              >
                {loadingResources ? (
                  <div className="resource-dropdown-empty">
                    <span className="loading-dots">
                      <span className="loading-dot" />
                      <span className="loading-dot" />
                      <span className="loading-dot" />
                    </span>
                  </div>
                ) : resourceError ? (
                  <div className="resource-dropdown-empty" style={{ color: "var(--status-error)" }}>
                    {resourceError}
                  </div>
                ) : filteredResources.length === 0 ? (
                  <div className="resource-dropdown-empty">
                    No resources match {clusterId ? `in cluster ${clusterId}` : ""}
                  </div>
                ) : (
                  filteredResources.slice(0, 60).map((res) => {
                    const parsed = parseProviderID(res.provider_id);
                    const isSelected = sameResourceIdentity(selectedResource, res);
                    return (
                      <div
                        key={`${res.provider}/${res.resource_type}/${res.provider_id}`}
                        className={`resource-dropdown-item${isSelected ? " highlighted" : ""}`}
                        role="option"
                        aria-selected={isSelected}
                        onClick={() => handleSelectResource(res)}
                      >
                        <div className="resource-dropdown-item-id">
                          <span style={{ color: "var(--text-dim)", marginRight: 4 }}>
                            {parsed.cluster ? `${parsed.cluster}/` : ""}
                            {parsed.namespace ? `${parsed.namespace}/` : ""}
                          </span>
                          <strong style={{ color: "var(--text-primary)" }}>{parsed.name}</strong>
                        </div>
                        <div className="resource-dropdown-item-meta">
                          {res.resource_type} · {res.provider}
                        </div>
                      </div>
                    );
                  })
                )}
              </div>
            )}
          </div>
        </div>

        <div className="form-section change-mode">
          <label className="form-section-label" htmlFor="investigate-change-mode">2. What kind of change is this?</label>
          <select
            id="investigate-change-mode"
            className="details-input"
            value={changeMode}
            onChange={(event) => {
              setChangeMode(event.target.value === "version" ? "version" : "resource");
              setValidateTransition(false);
              analysisRun.current += 1;
              setAnalyzing(false);
              setAnalysisResult(null);
              setAnalysisError(null);
            }}
          >
            <option value="resource">Resource change</option>
            <option value="version">Version transition</option>
          </select>
        </div>

        {changeMode === "resource" ? (
          <fieldset className="resource-change">
            <legend className="form-section-label">3. Resource change</legend>
            <div className="form-field">
              <span id="investigate-change-operation">Operation</span>
              <div className="change-type-grid" role="group" aria-labelledby="investigate-change-operation">
                {(["DELETE", "UPDATE", "SCALE", "REPLACE"] as ChangeType[]).map((ct) => {
                  const Icon =
                    ct === "DELETE" ? Trash2 :
                    ct === "UPDATE" ? Edit3 :
                    ct === "SCALE"  ? BarChart2 :
                    RefreshCw;
                  return (
                    <button
                      key={ct}
                      type="button"
                      className={`change-btn${changeType === ct ? " selected" : ""}`}
                      onClick={() => handleSelectChangeType(ct)}
                      aria-pressed={changeType === ct}
                    >
                      <Icon size={13} />
                      {ct}
                    </button>
                  );
                })}
              </div>
            </div>
            <div className="form-field">
              <label htmlFor="investigate-change-details">Change details (optional)</label>
              <input
                id="investigate-change-details"
                type="text"
                className="details-input"
                placeholder="Add details (e.g. replicas: 0)"
                value={details}
                onChange={(event) => setDetails(event.target.value)}
              />
            </div>
          </fieldset>
        ) : (
          <fieldset className="version-transition">
            <legend className="form-section-label">3. Version transition</legend>
            <div className="version-transition-component">
              <ComponentPicker
                resources={scopedResources}
                choice={componentChoice}
                invalid={componentUnavailable || (validateTransition && !componentChoice)}
                errorId={transitionError ? "version-transition-error" : undefined}
                onSelect={handleSelectComponent}
              />
              {componentChoice === "other" && (
                <div className="form-field">
                  <label htmlFor="investigate-component-name">Component name</label>
                  <input
                    id="investigate-component-name"
                    className="details-input"
                    type="text"
                    value={otherComponent}
                    aria-invalid={otherComponentInvalid || undefined}
                    aria-describedby={otherComponentInvalid ? "version-transition-error" : undefined}
                    onChange={(event) => setOtherComponent(event.target.value)}
                  />
                </div>
              )}
            </div>
            <VersionFields
              lookup={lookup}
              from={fromVersion}
              to={toVersion}
              customTarget={customTarget}
              onFromChange={setFromOverride}
              onToChange={(value, custom) => {
                setToVersion(value);
                setCustomTarget(custom);
              }}
            />
            {transitionError && (
              <p id="version-transition-error" className="version-transition-error" role="alert">
                {transitionError}
              </p>
            )}
          </fieldset>
        )}

        {/* Analyze button */}
        <div className="analyze-section">
          <button
            type="submit"
            className="analyze-btn"
            disabled={!selectedResource || analyzing}
            aria-busy={analyzing}
          >
            <Play size={13} />
            {analyzing ? "Analyzing…" : "Analyze Impact"}
          </button>
        </div>
      </form>

      {/* ── Analysis error ── */}
      {analysisError && (
        <div className="error-state" style={{ marginBottom: 16 }}>
          <AlertTriangle size={18} style={{ flexShrink: 0, marginTop: 2 }} />
          <div>
            <strong style={{ display: "block", marginBottom: 4 }}>Analysis Request Failed</strong>
            <p style={{ margin: "0 0 6px 0" }}>{analysisError}</p>
            <div style={{ fontSize: 11, color: "var(--text-secondary)" }}>
              Guidance: Verify that the Core Engine gRPC service is healthy and discovery state is synchronized for workspace <code>{workspaceId}</code>.
            </div>
          </div>
        </div>
      )}

      {!answer && !analysisError && (
        <section className="investigate-graph-state" aria-label="Dependency graph" role="status">
          {analyzing ? (
            <span className="loading-dots" aria-hidden="true">
              <span className="loading-dot" />
              <span className="loading-dot" />
              <span className="loading-dot" />
            </span>
          ) : <GitBranch size={20} aria-hidden="true" />}
          <div>
            <h2>{analyzing ? "Analyzing impact…" : "Dependency graph"}</h2>
            <p>
              {analyzing
                ? "Checking which dependencies could be affected."
                : selectedResource
                  ? "Run Analyze Impact to see which resources could be affected."
                  : "Choose a target resource, then run Analyze Impact."}
            </p>
          </div>
        </section>
      )}

      {/* ── Results ── */}
      {!analyzing && answer && (
        <div className="results-section">
          {/* Header */}
          <div style={{ marginBottom: 14 }}>
            <div style={{ display: "flex", alignItems: "flex-start", justifyContent: "space-between" }}>
              <div>
                <div className="page-section-label" style={{ marginBottom: 2 }}>Analysis Results</div>
                <div className="results-resource-name">
                  {parsedTarget?.name || answer.target.provider_id}
                </div>
                <div className="results-resource-meta">
                  <span>{answer.target.resource_type}</span>
                  {parsedTarget?.cluster && (
                    <>
                      <span className="results-meta-sep">|</span>
                      <span>cluster: {parsedTarget.cluster}</span>
                    </>
                  )}
                  {parsedTarget?.namespace && (
                    <>
                      <span className="results-meta-sep">|</span>
                      <span>namespace: {parsedTarget.namespace}</span>
                    </>
                  )}
                  <span className="results-meta-sep">|</span>
                  <span style={{ color: "var(--text-dim)" }}>{answer.target.provider_id}</span>
                </div>
              </div>
              {analysisTime && (
                <div className="results-status">
                  <div className="results-status-dot" />
                  <span className="results-status-label">Analysis Complete</span>
                  <span className="results-status-time">{timeAgo(analysisTime)}</span>
                </div>
              )}
            </div>
          </div>

          {/* Completeness / Partial notification if applicable */}
          {answer.completeness && !answer.completeness.is_complete && (
            <div
              style={{
                background: "rgba(245, 158, 11, 0.1)",
                border: "1px solid var(--status-warn)",
                color: "#fde68a",
                padding: "10px 14px",
                marginBottom: 16,
                fontSize: 12,
                display: "flex",
                gap: 10,
                alignItems: "center",
              }}
            >
              <ShieldAlert size={16} style={{ flexShrink: 0 }} />
              <div>
                <strong>Analysis Completeness: {answer.completeness.status}</strong>
                {answer.completeness.reasons && answer.completeness.reasons.length > 0 && (
                  <span style={{ marginLeft: 6 }}>
                    ({answer.completeness.reasons.join(", ")})
                  </span>
                )}
                <div style={{ fontSize: 11, color: "var(--text-secondary)", marginTop: 2 }}>
                  Some graph edges may be omitted because discovery collection was partial or degraded.
                </div>
              </div>
            </div>
          )}

          {/* Trustworthy Summary Stats (Derived strictly from real API response) */}
          <div className="summary-grid">
            <div className="summary-stat">
              <GitBranch size={20} className="summary-stat-icon" />
              <div className="summary-stat-body">
                <div className="summary-stat-value">{answer.summary.impacted_count}</div>
                <div className="summary-stat-label">Impacted resources</div>
                <div style={{ fontSize: 10, color: "var(--text-dim)", marginTop: 2 }}>
                  {answer.summary.direct_count} direct · {answer.summary.indirect_count} indirect
                </div>
              </div>
            </div>
            <div className="summary-stat">
              <Database size={20} className="summary-stat-icon" />
              <div className="summary-stat-body">
                <div className="summary-stat-value">
                  {answer.summary.max_depth} {answer.summary.max_depth === 1 ? "hop" : "hops"}
                </div>
                <div className="summary-stat-label">Max traversal depth</div>
              </div>
            </div>
            <div className="summary-stat">
              <Database size={20} className="summary-stat-icon" />
              <div className="summary-stat-body">
                <div className="summary-stat-value">{answer.paths?.length ?? 0}</div>
                <div className="summary-stat-label">Propagation paths</div>
              </div>
            </div>
            <div className="summary-stat">
              <HelpCircle size={20} className="summary-stat-icon" />
              <div className="summary-stat-body">
                <div className="summary-stat-value">{answer.evidence?.length ?? 0}</div>
                <div className="summary-stat-label">Evidence items</div>
              </div>
            </div>
          </div>

          <VersionCompatibility
            compatibility={answer.compatibility}
            requestedComponent={analysisResult?.component}
          />

          {/* Dependency Graph */}
          {answer.impacted_resources.length > 0 ? (
            <DependencyGraph
              target={answer.target}
              answer={answer}
              allRelationships={dependencies}
            />
          ) : (
            <section className="investigate-graph-state" aria-label="Dependency graph">
              <GitBranch size={20} aria-hidden="true" />
              <div>
                <h2>Dependency graph</h2>
                <p>No impacted resources were found in the observed graph.</p>
              </div>
            </section>
          )}

          {/* Tabbed Results */}
          <div className="results-tabs">
            <div className="tab-bar" role="tablist" aria-label="Analysis results">
              {tabs.map((t) => (
                <button
                  key={t.id}
                  className={`tab-btn${activeTab === t.id ? " active" : ""}`}
                  role="tab"
                  aria-selected={activeTab === t.id}
                  aria-controls={`tabpanel-${t.id}`}
                  id={`tab-${t.id}`}
                  onClick={() => setActiveTab(t.id)}
                >
                  {t.label}
                  {t.count !== undefined && ` (${t.count})`}
                </button>
              ))}
            </div>

            <div
              className="tab-panel"
              role="tabpanel"
              id={`tabpanel-${activeTab}`}
              aria-labelledby={`tab-${activeTab}`}
            >
              {activeTab === "impacted" && <ImpactedTable answer={answer} />}
              {activeTab === "paths" && <PathsTab answer={answer} />}
              {activeTab === "evidence" && <EvidenceTab answer={answer} />}
              {activeTab === "assumptions" && (
                <TextListTab
                  items={answer.change_assessment?.assumptions ?? []}
                  emptyMsg="No assumptions recorded for this analysis"
                />
              )}
              {activeTab === "limitations" && (
                <TextListTab
                  items={answer.change_assessment?.limitations ?? []}
                  emptyMsg="No limitations recorded for this analysis"
                />
              )}
              {activeTab === "diagnostics" && <DiagnosticsTab diagnostics={answer.diagnostics} />}
            </div>
          </div>
        </div>
      )}
    </div>
  );
};
