---
name: chatto-frontend-review
description: Review Chatto frontend implementation quality, including Svelte reactivity and lifecycle, component boundaries, design-system reuse, and unnecessary complexity. Use for every review that includes apps/frontend, including self-review, branch or PR review, and frontend architecture review.
---

# Chatto Frontend Review

Review the requested scope, including uncommitted changes when applicable.
Read [frontend instructions](../../../apps/frontend/AGENTS.md) and trace
changed behavior through its callers. Apply these rules before declaring the
review complete. Passing tests or the Svelte analyser do not replace this review.

Focus on frontend implementation quality: Svelte patterns, component boundaries,
design-system consistency, shared UI reuse, and simplicity. Check behavior where
these choices affect it. Leave broader application, API, and persistence
correctness to the general code review
([chatto-code-review](../chatto-code-review/SKILL.md)). A change being in a Svelte file does not
make every correctness concern part of this review.

## Rules

1. **Use existing event handlers.** Before adding an effect or lifecycle hook,
   check whether an existing handler can perform the action. For example, handle
   a new notification in the notification-update handler, rather than watching
   notification state with `$effect`.
2. **Derive values; do not synchronize copies.** Use `$derived` for computed
   state. Do not use `$effect` to copy state, calculate values, or initiate a
   business operation that belongs in an event handler.
3. **Avoid new `$effect` calls.** Require a concrete need to synchronize with
   an external system and evidence that existing handlers cannot own the work.
   Check dependencies, repeated execution, and cleanup.
4. **Avoid `untrack`.** Do not use it to hide dependencies, stop a feedback
   loop, or make an effect run only once. Fix the data flow. An intentional
   snapshot must explain why later changes must not affect its consumer.
   A hook or component that calls an owner's callback from its own effect can
   call it inside `untrack`, with a comment. The callback's reads belong to
   the owner, not to the effect. Prefer an effect that calls no callbacks.
5. **Avoid mount and unmount hooks for business behavior.** `onMount`,
   `onDestroy`, and effect cleanup are for resources whose lifetime belongs to
   the component. Do not use them to mark data read, save changes, or trigger
   requests merely because a component appears or disappears. Prefer existing
   owners for subscriptions and timers; use Svelte window/document handlers
   for browser events.
6. **Do not move the same problem into a wrapper.** An attachment, headless
   component, hook, reactive class, or keyed remount is not a valid fix merely
   because it hides `$effect`, `untrack`, or `onMount`. The actual trigger and
   owner must be correct. Genuine DOM/library setup and cleanup are valid
   lifecycle work; explain why the chosen lifetime is required.
7. **Keep component and state boundaries clear.** Keep reusable UI separate
   from screen-specific behavior. Avoid copied server state and extra flags or
   collections when existing state suffices. Keep rendering, derived expressions,
   and template helpers free of mutations. Use
   [chatto-client-placement](../chatto-client-placement/SKILL.md) when frontend
   code appears to own client responsibilities.
8. **Check component transitions and cleanup.** Check whether prop changes,
   navigation, focus changes, or disposal cause stale closures, duplicate
   subscriptions, repeated effects, or missing cleanup. A callback that a hook
   calls from an effect adds its reads to the dependencies of that effect.
   Tests should exercise these frontend integration points. Do not use this
   rule to redefine the application's retry, pagination, or persistence policy.
9. **Follow the design system.** User-facing changes must fit the existing
   design system. Reuse shared Tailwind utilities and Svelte components where
   possible. Check whether a new pattern fills a gap in the design system.
10. **Check the layout at wide and small viewport sizes.** For page layout
    changes, inspect the rendered page at a wide desktop size and a narrow,
    short viewport. Use the user's reported size when available. Check alignment
    against the intended container, text wrapping, and access to the first and
    last controls when content overflows. Review screenshots for defects;
    capturing them alone does not verify the layout.
11. **Exercise browser navigation for screen and step changes.** Check Back,
    Forward, reload, and direct entry to the relevant URL in the browser.
    Confirm the expected screen, focus, and draft retention or clearing. A
    component test that clicks forward does not establish history behavior.
    Use the URL for navigable screens and steps; reserve component-local state
    for interactions that do not need a history entry.

## Findings

Check changed effects, `untrack` calls and lifecycle hooks against rules 1–6
and the [Svelte rules](../../../apps/frontend/AGENTS.md#svelte-5-rules).
Report unjustified uses and attempts to bypass the lint rule. Give the
simpler integration point when one exists.

Apply the findings rules in `chatto-code-review`. Include the checks run and
any gaps. For review-only requests, do not edit files. This skill does not
require or authorize subagents.
