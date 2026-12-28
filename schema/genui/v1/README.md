# GenUI v1 (draft)

A GenUI document describes one complete view. An application can create it
with ordinary JSON. Start with the [voting view](examples/poll-voting.json)
and the [results view](examples/poll-results.json). The same document can
appear on different surfaces. Its container supplies identity, audience,
revision, delivery, lifetime and fallback text.

The [JSON Schema](document.schema.json) uses Draft 2020-12. Apply the
additional limits below. This draft can change during the Poll Bot prototype.
Freeze v1 before public release. After that, new fields and components need
a new version.

Check for `messageUIForms` in `ListFeatures` before using forms, sections,
field groups, action bars, quiet buttons, icons, badges, key-value lists or progress indicators. These extend draft v1. The original `messageUI` feature covers only
the first six components. There is no per-reader version negotiation.
Older readers reject a document with an unknown component in full. Supply fallback text where
older clients need it.

## Components

Set `version` to the number `1`. Set `root` to one component. Each component
has a `type`. The client controls styling, spacing, focus and layout.

| Type           | Required fields            | Behavior                                                                                                                                                                                                     |
| -------------- | -------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `stack`        | `children`                 | Arrange the children vertically in array order.                                                                                                                                                              |
| `row`          | `children`                 | Arrange the children horizontally in reading order. Wrap when space runs out.                                                                                                                                |
| `section`      | `title`, `children`        | Group related content under a title with the label rules. Optional plain-text `description` up to 512 code points.                                                                                           |
| `actions`      | `children`                 | Arrange buttons in document order. Align to the end and wrap as needed.                                                                                                                                      |
| `fieldGroup`   | `label`, `children`        | Number related alternatives in a form. Use the label rules.                                                                                                                                                  |
| `text`         | `text`                     | Show 1–4096 Unicode code points. The optional `variant` is `body` (default), `heading`, `muted` or `code`.                                                                                                   |
| `button`       | `label`, `action`          | Use a native button. The optional `variant` is `default`, `quiet`, `primary` or `danger`. Optional decorative `icon` accepts only `plus`. When `disabled` is true, prevent activation. It defaults to false. |
| `badge`        | `label`                    | Short status text. Optional `tone` is `neutral` (default), `info`, `success`, `warning` or `danger`. Convey the meaning in the label.                                                                        |
| `keyValueList` | `items`                    | Show 1–20 ordered pairs. Each has a `label` and a plain-text `value` of 1–512 code points. Labels can repeat.                                                                                                |
| `progress`     | `label`                    | Show a running task. Supply both `value` and `max` under the meter rules or omit both for unknown progress.                                                                                                  |
| `choice`       | `name`, `label`, `options` | Select one option with radio buttons or a dropdown.                                                                                                                                                          |
| `checkbox`     | `name`, `label`            | Toggle an independent option.                                                                                                                                                                                |
| `meter`        | `label`, `value`, `max`    | Show the current value and maximum. Expose both to assistive technology. Require `0 <= value <= max` and `max > 0`. Use text for an empty poll with no votes.                                                |
| `form`         | `id`, `children`           | Group fields and actions vertically.                                                                                                                                                                         |
| `input`        | `name`, `label`            | Edit one line of plain text.                                                                                                                                                                                 |
| `textarea`     | `name`, `label`            | Edit multiple lines of plain text.                                                                                                                                                                           |
| `divider`      | None                       | Separate adjacent sections.                                                                                                                                                                                  |

Layouts need at least one child. Stacks, rows, sections and forms accept
`gap` of `none`, `small`, `medium` or `large`. The client chooses spacing when omitted. Use a visible, descriptive label of up to
128 Unicode code points for every `label`, including option and item labels.
Display all strings literally. Never interpret markup, run code, create
automatic links or load resources from the document.

## Actions and replacement

Each button has an `action` object. Give it a case-sensitive `id` of 1–64
ASCII letters, digits, underscores or hyphens. IDs must be unique across
the document, including disabled buttons. Optional `data` is an opaque JSON
object. It can contain nested values. Anyone who receives the document
can read it. Never include secrets.

A replacement supersedes the whole view. Discard old controls and apply
defaults to omitted fields. No fields merge. Resolve an action ID against
the authorized revision that contained it. Use the data from that view.
A reused ID in another revision does not authorize an old action.

## Forms

A form arranges its children like a stack. Use up to four forms in a
document. Give each a unique `id`. Do not nest forms. A field belongs
to its enclosing form, even inside a row or stack. Allow up to 32 fields
per form, including disabled fields. Each field needs a unique `name`
within that form. Both IDs and names start with an ASCII letter followed
by up to 63 ASCII letters, digits, underscores or hyphens. Case matters.

Use a visible field `label` with the same rules as a button label.
A `fieldGroup` contains one or more inputs or textareas and at most one
final ordinary button. Use it only for repeated alternatives with the same
meaning. Number the fields in document order under the visible group label.
Keep each field label as its accessible name. For mixed required and
optional fields, show individual labels and required markers instead.
A section or group preserves the enclosing form scope and draft keys.
Optional `description` and `error` each allow 512 Unicode code points.
Use `placeholder` for a short example (up to 256). It cannot replace the
label. Use plain text throughout. Never ask for passwords or secrets.

- `input` accepts one line of up to 1,024 code points. Reject CR and LF.
- `textarea` accepts up to 8,000 code points. Use LF for line breaks.
  Reject CR. Optional `rows` is an integer from 2 to 16 (default 4).
- For text fields, `minLength` defaults to zero. `maxLength` defaults to the field limit.
  Both are integers. Require a positive maximum at most the field limit
  and a minimum between zero and the maximum. Count Unicode code points.
- `value` supplies the initial text (default empty). It must fit the
  maximum and follow the line break rules. It can be incomplete.
  `required` and `disabled` both default to false.

### Selection fields

See the [selection example](examples/selection.json). Choice and checkbox
fields use the same form scope, field count, name, label, description,
error, disabled and required rules as text fields. Do not place them
in a `fieldGroup`. They accept no text length or placeholder settings.

- A `choice` has 1–20 options, each with a `label` and a unique `value`
  that follows the field name syntax. The optional `appearance` is
  `radio` (default) or `select`. Both send the option value. Keep its
  meaning stable across replacements. Optional choices can be cleared.
- A `checkbox` sends `"true"` when checked. A required box must be checked.
- The initial `value` and the submitted value use the same strings.
  The empty string means no choice or unchecked and is the default.
  It is valid initially even for a required field. A submission must
  supply a nonempty value for each required field.
- Changing the appearance preserves an edit. Discard a choice edit and
  use the new default when the selected option disappears or an empty
  selection becomes required. Never send a selection on change.

### Submit one form

Only a button inside a form can set `action.submit`. The enclosing form
is the only possible target. Action IDs stay unique across the document.

Set `action.submit` to `true` to validate and send the complete form.
Omit it on ordinary buttons such as Add option and Cancel. These actions
skip validation and send no fields. No other value is valid.

Require exactly one string per enabled field,
including empty optional values. Reject missing, duplicate, disabled and
unknown names. Enforce the field maximum and line break rules. Limit the
sum of the UTF-8 byte lengths of all submitted names and values to 32,768.
Keep text exactly as entered. Do not trim or normalize it.

Each required field must contain a character that matches
the schema's non-blank label pattern. Check `minLength` for every nonempty
value. An empty optional value passes. The client and server apply the
same checks. The application still checks its own rules.

Compare [Create poll](examples/poll-create.json) with
[Add option](examples/poll-add-option.json) and
[field errors](examples/poll-errors.json). The [feedback example](examples/feedback.json)
shows independent forms. A replacement changes the document. Local edits
have a separate [lifecycle](../../../docs/adr/ADR-139-message-genui-latest-views.md#form-state-and-submission).

## Validation

1. Limit the received UTF-8 JSON text to 32,768 bytes, including whitespace.
   The server rejects duplicate keys, malformed Unicode and invalid JSON.
   Limit JSON depth to 64 (document at zero, add one per property or array
   element). Use finite binary64 numbers. Send exact large identifiers as strings.
2. Check the version. Limit the component tree to 100 nodes and eight levels,
   counting the root as one node at level one.
3. Validate against the schema. Reject unknown types and fields. Check action
   ID uniqueness, meter ranges and the form rules across the validated tree.
4. Limit each action's `data` to 2,048 UTF-8 bytes after compact encoding.
   Use Go `encoding/json.Marshal` escaping. For JavaScript, count the bytes
   of `JSON.stringify` with six-byte Unicode escapes for `<`, `>`, `&`,
   U+2028 and U+2029. Count negative zero as two bytes (`-0`).

Reject an invalid publication in full. If a reader encounters an invalid or
unsupported document, show the container's fallback without interactive
controls. Never display a partial view or include input in diagnostics.

## Conformance

Both suites read the examples, [invalid documents](invalid.json), [boundary cases](cases.json) and [form cases](forms.json). Replace each `@` in a case template with
`count` copies of `repeat` before parsing. Omitted values default to zero and the empty string. The Go suite also checks raw
input that loses information when parsed by JavaScript.

From the repository root, run the Go check without caching because the
fixtures live outside the Go module.

```sh
(cd cli && mise x -- go test -count=1 -timeout 30s ./internal/genui)
mise x -- pnpm --filter @chatto/client exec vitest run src/genui.test.ts
```
