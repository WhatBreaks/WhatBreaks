import assert from "node:assert/strict";
import test from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { ComponentPicker } from "./ComponentPicker.tsx";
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
