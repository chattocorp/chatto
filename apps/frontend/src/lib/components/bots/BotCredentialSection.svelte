<script module lang="ts">
  export type BotCredentialSectionItem = {
    id: string;
    name: string;
    createdAt: string;
    lastUsed: string;
  };

  export type BotCredentialSectionLabels = {
    title: string;
    description: string;
    create: string;
    name: string;
    createdAt: string;
    lastUsed: string;
    empty: string;
    limitReached: string;
    revoke: string;
    revokeWarning: string;
    issuedTitle: string;
    issuedWarning: string;
    copied: string;
  };
</script>

<script lang="ts">
  import type { Snippet } from 'svelte';
  import ShowOnceCredentialDialog from './ShowOnceCredentialDialog.svelte';
  import { ConfirmDialog, DetailItem, FormDialog } from '$lib/ui';
  import BotIntegrationSection from './BotIntegrationSection.svelte';
  import BotIntegrationDetails from './BotIntegrationDetails.svelte';
  import { Button, TextInput } from '$lib/ui/form';

  let {
    idPrefix,
    testId,
    items,
    labels,
    createIcon,
    readOnly,
    limit = 20,
    createFields,
    oncreateopen,
    oncreate,
    onrevoke
  }: {
    idPrefix: string;
    testId: string;
    items: BotCredentialSectionItem[];
    labels: BotCredentialSectionLabels;
    createIcon: string;
    readOnly?: { message?: string };
    limit?: number;
    /** Optional integration fields. Receives whether credential issuance is pending. */
    createFields?: Snippet<[boolean]>;
    /** Resets caller-owned creation fields each time the dialog opens. */
    oncreateopen?: () => void;
    /** Returns the show-once credential, or null when creation did not complete for this target. */
    oncreate: (name: string) => Promise<string | null>;
    /** Returns true when revocation completed for this target. */
    onrevoke: (id: string) => Promise<boolean>;
  } = $props();

  let createVisible = $state(false);
  let createName = $state('');
  let createLoading = $state(false);
  let issuedVisible = $state(false);
  let issuedValue = $state('');
  let revokeVisible = $state(false);
  let revokeId = $state('');
  let revokeLoading = $state(false);

  const normalizedName = $derived(createName.trim());
  const atLimit = $derived(items.length >= limit);

  function openCreate() {
    createName = '';
    oncreateopen?.();
    createVisible = true;
  }

  async function createCredential() {
    if (!normalizedName) return;
    createLoading = true;
    try {
      const value = await oncreate(normalizedName);
      if (!value) return;
      createVisible = false;
      issuedValue = value;
      issuedVisible = true;
    } finally {
      createLoading = false;
    }
  }

  function openRevoke(id: string) {
    revokeId = id;
    revokeVisible = true;
  }

  async function revokeCredential() {
    if (!revokeId) return;
    revokeLoading = true;
    try {
      if (await onrevoke(revokeId)) revokeVisible = false;
    } finally {
      revokeLoading = false;
    }
  }
</script>

<!-- @component Manages one named bot-credential collection, including create, show-once, and revoke dialogs. -->
<BotIntegrationSection
  title={labels.title}
  description={labels.description}
  {testId}
  {items}
  empty={labels.empty}
>
  {#snippet actions()}{#if !readOnly}
      <Button size="sm" disabled={atLimit} onclick={openCreate}>
        <span class={createIcon} aria-hidden="true"></span>
        {labels.create}
      </Button>
    {/if}{/snippet}
  {#snippet details(item)}
    <BotIntegrationDetails name={item.name}>
      <DetailItem label={labels.createdAt}>{item.createdAt}</DetailItem>
      <DetailItem label={labels.lastUsed}>{item.lastUsed}</DetailItem>
    </BotIntegrationDetails>
  {/snippet}
  {#snippet itemActions(item)}{#if !readOnly}
      <Button
        size="sm"
        variant="danger-secondary"
        label={labels.revoke}
        title={labels.revoke}
        onclick={() => openRevoke(item.id)}
      >
        <span class="iconify icon-[uil--times-circle]" aria-hidden="true"></span>
      </Button>
    {/if}{/snippet}
  {#snippet footer()}
    {#if readOnly?.message || (!readOnly && atLimit)}<div
        class="border-t border-border px-5 py-3 text-muted"
      >
        {readOnly?.message ?? labels.limitReached}
      </div>{/if}
  {/snippet}
</BotIntegrationSection>

<FormDialog
  bind:visible={createVisible}
  title={labels.create}
  size="sm"
  submitLabel={labels.create}
  submitIcon="iconify icon-[uil--plus]"
  loading={createLoading}
  disabled={!normalizedName}
  onsubmit={createCredential}
  onclose={() => (createVisible = false)}
>
  <TextInput
    id={`create-${idPrefix}-name`}
    label={labels.name}
    maxlength={64}
    required
    bind:value={createName}
  />
  {@render createFields?.(createLoading)}
</FormDialog>

<ShowOnceCredentialDialog
  bind:visible={issuedVisible}
  bind:value={issuedValue}
  pending={createLoading}
  title={labels.issuedTitle}
  warning={labels.issuedWarning}
  copiedMessage={labels.copied}
/>

<ConfirmDialog
  bind:visible={revokeVisible}
  title={labels.revoke}
  actionLabel={labels.revoke}
  loading={revokeLoading}
  onconfirm={revokeCredential}
  onclose={() => (revokeVisible = false)}
>
  {labels.revokeWarning}
</ConfirmDialog>
