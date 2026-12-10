import assert from "node:assert/strict";
import test from "node:test";
import { resourceKey } from "./resource.ts";
import { validateVersionTransition } from "./versionTransition.ts";

const resource = {
  provider: "kubernetes",
  resource_type: "service",
  provider_id: "cluster/data/postgresql",
};
const choice = resourceKey(resource);

test("requires a component when version transition mode is blank", () => {
  assert.equal(validateVersionTransition("", undefined, "", " ", "").error, "Select a component or choose Other to enter a name.");
});

test("requires a live graph selection for a discovered component", () => {
  assert.ok(validateVersionTransition("", undefined, "", "", "16").error);
  assert.ok(validateVersionTransition(choice, undefined, "", "15", "16").error);
});

test("requires both versions for the selected component", () => {
  assert.ok(validateVersionTransition(choice, resource, "", " ", "16").error);
  assert.ok(validateVersionTransition(choice, resource, "", "15", "").error);
});

test("accepts a manually entered component outside the graph through Other", () => {
  assert.deepEqual(validateVersionTransition("other", undefined, " Custom Component ", "1.0", "2.0"), {
    transition: { component: "Custom Component", from_version: "1.0", to_version: "2.0" },
  });
});

test("requires a nonblank manual component name and both versions", () => {
  assert.equal(validateVersionTransition("other", undefined, " ", "1.0", "2.0").error, "Enter a component name.");
  assert.ok(validateVersionTransition("other", undefined, "Custom Component", "", "2.0").error);
});

test("sends the selected resource name and the trimmed versions", () => {
  assert.deepEqual(validateVersionTransition(choice, resource, "", " 15.8", "16.1 "), {
    transition: { component: "postgresql", from_version: "15.8", to_version: "16.1" },
  });
});
