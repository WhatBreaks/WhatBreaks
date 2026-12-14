import test from "node:test";
import assert from "node:assert/strict";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { HELP_DOCS_URL, TopBar } from "./TopBar.tsx";

test("TopBar help button is a real button with a descriptive destination", () => {
  const markup = renderToStaticMarkup(createElement(TopBar, { breadcrumb: ["Dashboard"] }));

  assert.match(markup, /<button[^>]*class="topbar-help"[^>]*type="button"/);
  assert.match(markup, /aria-label="Open WhatBreaks documentation in a new tab"/);
  assert.match(markup, /title="Open WhatBreaks documentation"/);
  assert.match(markup, />\?</);
  assert.equal(HELP_DOCS_URL, "https://github.com/WhatBreaks/WhatBreaks#readme");
});
