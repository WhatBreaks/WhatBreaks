# Compatibility knowledge packs

The Rust core can load reviewed release evidence from JSON bytes through
`wb_core_engine::knowledge_pack::load_knowledge_pack`. The bundled PostgreSQL
and Kubernetes packs are defined in `core-engine/knowledge-packs/`. They cover
specific configuration and API removals from official release documentation.

Each pack has a numeric `schema_version`, a `component` matching the upgrade
transition, and one or more claims. A claim has `applies_from` and `applies_to`
ranges, an `effect`, a statement, and a `source`. Each range uses the existing
dotted-numeric version ordering. Use an exclusive upper bound for the old
versions and an inclusive lower bound for the release that introduced the
change. For example, PostgreSQL's `promote_trigger_file` removal applies to
upgrades from below 16 to 16 or later.

A source records its HTTPS URL, title, authority, review date, and SHA-256 of the
document bytes reviewed. When adding an entry, verify the statement against the
official source and qualify risks that depend on particular configuration or
usage. The loader validates the format and metadata. Reviewers verify the
source and claim itself.

Claim IDs are derived from the component and parsed claim contents. Formatting
and claim ordering leave those IDs unchanged. The loader validates packs
offline and rejects malformed packs and duplicate claims. Callers can
pass the loaded records to `analyze_version_compatibility`. An upgrade outside
the evidence ranges produces an unknown assessment.

This change provides the packs and loader. The API and upgrade report continue
to use the existing interfaces.
