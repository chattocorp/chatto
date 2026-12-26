# FDR-072: Feature Catalog

**Status:** Active
**Last reviewed:** 2026-12-26

## Behavior

The documentation lists released features by category and maturity. Readers
can filter the list. Stable features have support for normal use. Beta features are ready for wider testing. Experimental
features can change substantially. Deprecated features still work but can
go away. The list excludes proposed, planned and retired features.

In the settings overview, selected cards show a label for beta, experimental or
deprecated features. The app uses the maturity for that discovery ID from
the selected server's last successful feature lookup (FDR-031). A stable
value hides the label. During discovery, after a failed lookup or when a
value is missing or unknown, the app uses its bundled catalog. A server
upgrade can change the label at the next discovery. Labels do not affect
permissions, compatibility or local choices (FDR-059).

## Rationale

The same feature can have several server capabilities, each with a different
release date. A capability's introduction date applies only to that capability.
Keeping maturity separate lets an operator check stability without assuming
that a server has enabled the feature.
