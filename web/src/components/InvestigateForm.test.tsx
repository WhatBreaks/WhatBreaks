import assert from "node:assert/strict";
import test from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { ComponentPicker } from "./ComponentPicker.tsx";
import { VersionFields, type DeclaredVersionLookup } from "./VersionFields.tsx";
import { ScopeSelectors, Sidebar } from "./Sidebar.tsx";
import { impactChangePayload } from "../utils/investigateChange.ts";
import { resourceKey } from "../utils/resource.ts";

const resource = {
  provider: "kubernetes",
  resource_type: "service",
  provider_id: "cluster/data/postgresql",
  first_observed_at: "",
  last_observed_at: "",
};

test("renders the selected component in a single editable combobox", () => {
  const html = renderToStaticMarkup(React.createElement(ComponentPicker, {
    resources: [resource],
    choice: resourceKey(resource),
    onSelect: () => {},
  }));
  assert.equal(html.match(/<input\b/g)?.length, 1);
  assert.match(html, /role="combobox"/);
  assert.match(html, /aria-autocomplete="list"/);
  assert.match(html, /value="cluster\/data\/postgresql"/);
  assert.doesNotMatch(html, /<select\b|Select a component/);
});

test("renders scope controls in the Investigate sidebar", () => {
  const scopeControls = React.createElement(ScopeSelectors, {
    workspaceId: "staging",
    clusterId: "cluster",
    onWorkspaceChange: () => {},
    onClusterChange: () => {},
  });
  const html = renderToStaticMarkup(React.createElement(Sidebar, {
    activePage: "investigate",
    onNavigate: () => {},
    scopeControls,
    userName: "Reviewer",
  }));
  assert.match(html, /class="sidebar-bottom".*id="workspace-select".*id="cluster-select"/);
});

test("serializes only the active change mode", () => {
  const transition = { component: "postgresql", from_version: "15", to_version: "16" };
  assert.deepEqual(impactChangePayload({ mode: "version", transition }), {
    version_transition: transition,
  });
  assert.deepEqual(impactChangePayload({ mode: "resource", changeType: "SCALE", details: " replicas: 0 " }), {
    proposed_change: { change_type: "SCALE", details: "replicas: 0" },
  });
});

function renderVersionFields(lookup: DeclaredVersionLookup, from = "", to = "", customTarget = false) {
  return renderToStaticMarkup(React.createElement(VersionFields, {
    lookup, from, to, customTarget, onFromChange: () => {}, onToChange: () => {},
  }));
}

test("renders the declared current value and groups selectable prior tags", () => {
  const html = renderVersionFields({ status: "ready", versions: { current: "16.4", observed: ["16.2", "15.9"] } }, "16.4", "15.9");
  assert.match(html, /id="investigate-from-version"[^>]*value="16.4"/);
  assert.match(html, /Latest declared image tag: 16.4/);
  assert.match(html, /<optgroup label="Previously declared">/);
  assert.match(html, /<option value="15.9" selected="">15.9<\/option>/);
  assert.doesNotMatch(html, /<option value="16.4"/);
});

test("keeps intentionally edited versions when history is present", () => {
  const html = renderVersionFields({ status: "ready", versions: { current: "16.4", observed: ["16.2"] } }, "17.0", "18.0", true);
  assert.match(html, /id="investigate-from-version"[^>]*value="17.0"/);
  assert.match(html, /id="investigate-custom-target-version"[^>]*value="18.0"/);
  assert.match(html, /<option value="custom" selected=""/);
});

test("renders immediate target entry during loading, on failure, and with empty history", () => {
  for (const lookup of [
    { status: "loading" },
    { status: "error" },
    { status: "ready", versions: { current: "16.4", observed: [] } },
  ] satisfies DeclaredVersionLookup[]) {
    const html = renderVersionFields(lookup);
    assert.match(html, /<input id="investigate-to-version"/);
    assert.doesNotMatch(html, /<select/);
    assert.match(html, /enter a target version/i);
  }
});

test("offers historical tags alongside immediate manual entry when current is unknown", () => {
  const html = renderVersionFields({ status: "ready", versions: { observed: ["16.2"], reason: "The latest image includes a digest." } });
  assert.match(html, /The latest image includes a digest/);
  assert.match(html, /<optgroup label="Previously declared">/);
  assert.match(html, /<input id="investigate-custom-target-version"/);
});
