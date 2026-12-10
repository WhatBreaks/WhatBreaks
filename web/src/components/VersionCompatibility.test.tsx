import assert from "node:assert/strict";
import test from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { VersionCompatibility } from "./ImpactResultView";
import type { CompatibilityFinding, CompatibilityResult } from "../types";

const breaking: CompatibilityFinding = {
  component: "postgresql",
  effect: "BREAKING",
  claim: "The standby promotion trigger setting was removed.",
  source: {
    url: "https://www.postgresql.org/docs/16/release-16.html",
    title: "PostgreSQL 16 release notes",
    reviewed_on: "2026-12-01",
    content_hash: "sha256:fixture",
    authority: "OFFICIAL",
  },
};

function renderCompatibility(compatibility?: CompatibilityResult, requestedComponent?: string) {
  return renderToStaticMarkup(React.createElement(VersionCompatibility, { compatibility, requestedComponent }));
}

test("omits the compatibility section for a legacy answer", () => {
  assert.equal(renderCompatibility(), "");
});

test("explains missing compatibility data for a submitted component", () => {
  assert.match(renderCompatibility(undefined, "custom-component"), /No compatibility data is available for custom-component/);
  assert.match(renderCompatibility({
    status: "NO_PACK_FOR_COMPONENT",
    findings: [],
    reasons: [],
  }, "custom-component"), /No compatibility data is available for custom-component/);
});

test("shows effects, claim text and the evidence link", () => {
  const html = renderCompatibility({
    status: "FINDINGS_FOUND",
    findings: [breaking, {
      component: "postgresql",
      effect: "NON_BREAKING",
      claim: "This setting remains available.",
    }],
    reasons: [],
  });
  assert.match(html, />Breaking</);
  assert.match(html, />Non-breaking</);
  assert.match(html, /The standby promotion trigger setting was removed/);
  assert.match(html, /href="https:\/\/www\.postgresql\.org\/docs\/16\/release-16\.html">PostgreSQL 16 release notes</);
});

test("distinguishes a missing pack from an inspected transition without findings", () => {
  const missing = renderCompatibility({
    status: "NO_PACK_FOR_COMPONENT",
    findings: [],
    reasons: ["NO_PACK_FOR_COMPONENT"],
  });
  assert.match(missing, /No compatibility data for this component/);
  assert.doesNotMatch(missing, /breaking changes/i);
  assert.doesNotMatch(missing, /Severity|Confidence|NO_PACK_FOR_COMPONENT/);

  const empty = renderCompatibility({
    status: "NO_FINDINGS",
    findings: [],
    reasons: ["NO_APPLICABLE_EVIDENCE"],
  });
  assert.match(empty, /No applicable compatibility findings for this transition/);
});

test("only links to absolute HTTP or HTTPS evidence URLs", () => {
  const html = renderCompatibility({
    status: "FINDINGS_FOUND",
    findings: [{
      ...breaking,
      source: { ...breaking.source!, url: "/local-docs" },
    }],
    reasons: [],
  });
  assert.match(html, /The standby promotion trigger setting was removed/);
  assert.doesNotMatch(html, /href=/);
});

test("asks for both versions when a version is unknown", () => {
  const html = renderCompatibility({
    status: "NO_FINDINGS",
    findings: [],
    reasons: ["UNKNOWN_VERSION"],
  });
  assert.match(html, /Enter both versions to check compatibility/);
});

test("shows the optional upgrade risk report as plain text", () => {
  const html = renderCompatibility({
    status: "FINDINGS_FOUND",
    findings: [breaking],
    reasons: [],
    upgrade_risk_report: "Possible dependents of <database>\n- report-consumer (1 hops)",
  });
  assert.match(html, /<summary>Upgrade risk report<\/summary>/);
  assert.match(html, /Possible dependents of &lt;database&gt;/);
  assert.match(html, /report-consumer/);
  assert.doesNotMatch(html, /<database>/);
  assert.doesNotMatch(html, /Severity|Confidence/);
});

test("shows structured upgrade risk ratings and the affected dependency path", () => {
  const database = { provider: "kubernetes", resource_type: "Service", provider_id: "cluster/data/postgresql" };
  const consumer = { provider: "kubernetes", resource_type: "Deployment", provider_id: "cluster/apps/report-consumer" };
  const html = renderCompatibility({
    status: "FINDINGS_FOUND",
    findings: [breaking],
    reasons: [],
    upgrade_risk: {
      severity: "HIGH",
      confidence: "VERIFIED",
      affected_resource_paths: [{
        resources: [database, consumer],
        relationships: [{ source: consumer, target: database, kind: "READS_FROM", category: "DATA" }],
      }],
      dependency_completeness: { is_complete: true, status: "COMPLETE" },
    },
  });
  assert.match(html, />Severity: High</);
  assert.match(html, />Confidence: Verified</);
  assert.match(html, />Affected resources \(1\)</);
  assert.match(html, /class="path-node target-node"[^>]*>postgresql</);
  assert.match(html, /class="path-edge">READS_FROM</);
  assert.match(html, /class="path-node"[^>]*>report-consumer</);
  assert.doesNotMatch(html, /UPGRADE_RISK_(SEVERITY|CONFIDENCE)_|NO_PACK_FOR_COMPONENT|>Severity: HIGH<|>Confidence: VERIFIED</);
  assert.doesNotMatch(html, /Dependency completeness/);
});

test("shows incomplete dependency traversal and an empty affected paths list", () => {
  const html = renderCompatibility({
    status: "FINDINGS_FOUND",
    findings: [breaking],
    reasons: [],
    upgrade_risk: {
      severity: "UNKNOWN",
      confidence: "INFERRED",
      affected_resource_paths: [],
      dependency_completeness: {
        is_complete: false,
        status: "PARTIAL",
        reasons: ["Discovery was partial", "Some graph edges were unavailable"],
      },
    },
  });
  assert.match(html, />Severity: Unknown</);
  assert.match(html, />Confidence: Inferred</);
  assert.match(html, /No affected dependents were found in the observed graph/);
  assert.match(html, /Dependency completeness: PARTIAL/);
  assert.match(html, /Discovery was partial, Some graph edges were unavailable/);
});
