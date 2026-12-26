# FDR-072: Feature Catalog

**Status:** Active
**Last reviewed:** 2026-12-26

## Behavior

The documentation lists released features by category and maturity. Readers
can filter the list. Stable features have support for normal use. Beta features are ready for wider testing. Experimental
features can change substantially. Deprecated features still work but can
go away. The list excludes proposed, planned and retired features.

The public `ListFeatures` catalog includes the same published products.
A product has matching `id` and `product_id` fields. Separate entries with
the same `product_id` describe specific capabilities. For example, the
release that introduced private rooms does not date the entire rooms feature.
The `client_only` flag identifies app features that need no dedicated server
support. A catalog entry does not imply that a server enables the feature.

Server information lists products in alphabetical order with the maturity
that the selected server reports. Each product has a card. The next card goes
in the shortest column. The card shows
**Client only** when the server sets `client_only` to true.
Expand the card to see its capabilities.
Search opens the details when a capability matches. Products and capabilities each show
their own introduction version if the selected server reports it.
By default, the list includes all products.
Readers can select a category and a maturity level and hide client-only products.
The app looks up each product ID in its bundled catalog and shows the category
above the product name. Select the category or maturity badge on a card to
filter the list. Select it again to clear only that filter.
Products with no known category have no category label
and appear only under **All categories**.
All filters apply to whole products and work with search. Products without
a reported maturity appear only under **All maturity levels**.
Search matches names and descriptions and keeps the entire matching group.
Entries without a matching product appear separately. If the server omits
maturity, the entry has no label. The section stays hidden if no entry reports a
product ID. Older servers can supply upgrade advice alone.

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
