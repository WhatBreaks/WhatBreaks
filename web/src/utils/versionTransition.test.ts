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

test("allows resource-only analysis when the optional transition is blank", () => {
  assert.deepEqual(validateVersionTransition("", undefined, resource, " ", ""), {});
});

test("requires a live graph selection and blocks Other", () => {
  assert.ok(validateVersionTransition("", undefined, resource, "", "16").error);
  assert.ok(validateVersionTransition(choice, undefined, resource, "15", "16").error);
  assert.ok(validateVersionTransition("other", undefined, resource, "15", "16").error);
});

test("requires both versions for the selected component", () => {
  assert.ok(validateVersionTransition(choice, resource, resource, " ", "16").error);
  assert.ok(validateVersionTransition(choice, resource, resource, "15", "").error);
});

test("requires the impact target to match the component identity", () => {
  const otherTarget = { ...resource, resource_type: "deployment" };
  assert.ok(validateVersionTransition(choice, resource, otherTarget, "15", "16").error);
});

test("sends the selected resource name and the trimmed versions", () => {
  assert.deepEqual(validateVersionTransition(choice, resource, resource, " 15.8", "16.1 "), {
    transition: { component: "postgresql", from_version: "15.8", to_version: "16.1" },
  });
});
