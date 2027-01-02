import { beforeAll } from 'vitest';
import { loadLocaleMessages } from '$lib/i18n/messages';

// Standalone management components do not run the route catalog loader.
beforeAll(() => loadLocaleMessages('en-GB'));

import { describe, it, expect, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import '../../../app.css';
import RoleForm from './RoleForm.svelte';

// Type helper - vitest-browser-svelte handles target internally but types don't reflect this
async function renderRoleForm(
  props: Partial<{
    name: string;
    displayName: string;
    description: string;
    pingable: boolean;
    saving: boolean;
    submitLabel: string;
    savingLabel: string;
    hint: string;
    onSubmit: () => void;
  }>
) {
  const defaultProps = {
    name: '',
    displayName: '',
    description: '',
    pingable: false,
    saving: false,
    submitLabel: 'Save',
    savingLabel: 'Saving...',
    onSubmit: vi.fn(),
    ...props
  };
  return render(RoleForm, { props: defaultProps });
}

import { q } from '$lib/test-utils';

describe('RoleForm', () => {
  describe('form rendering', () => {
    it('renders name input', async () => {
      const { container } = await renderRoleForm({});
      await expect.element(q(container, '#name')).toBeInTheDocument();
    });

    it('renders display name input', async () => {
      const { container } = await renderRoleForm({});
      await expect.element(q(container, '#displayName')).toBeInTheDocument();
    });

    it('renders description textarea', async () => {
      const { container } = await renderRoleForm({});
      await expect.element(q(container, '#description')).toBeInTheDocument();
    });

    it('renders pingable checkbox', async () => {
      const { container } = await renderRoleForm({});
      await expect.element(q(container, '#pingable')).toBeInTheDocument();
    });

    it('renders submit button with custom label', async () => {
      const { container } = await renderRoleForm({ submitLabel: 'Create role' });
      const button = q(container, 'button[type="submit"]');
      await expect.element(button).toMatchTextContent('Create role');
      await expect.element(button).toHaveClass('btn-action');
    });

    it('puts the hint above the submit button at the end edge', async () => {
      const { container, getByText } = await renderRoleForm({ hint: 'Assign permissions later' });
      const button = q(container, 'button[type="submit"]')!.getBoundingClientRect();
      const form = q(container, 'form')!.getBoundingClientRect();
      expect(
        getByText('Assign permissions later').element().getBoundingClientRect().bottom
      ).toBeLessThanOrEqual(button.top);
      expect(button.right).toBeCloseTo(form.right, 0);
    });
  });

  describe('form validation', () => {
    it('submit button is disabled when name is empty', async () => {
      const { container } = await renderRoleForm({ name: '', displayName: 'Test' });
      await expect.element(q(container, 'button[type="submit"]')).toBeDisabled();
    });

    it('submit button is disabled when displayName is empty', async () => {
      const { container } = await renderRoleForm({ name: 'test', displayName: '' });
      await expect.element(q(container, 'button[type="submit"]')).toBeDisabled();
    });

    it('submit button is enabled when both name and displayName are filled', async () => {
      const { container } = await renderRoleForm({ name: 'test', displayName: 'Test Role' });
      await expect.element(q(container, 'button[type="submit"]')).toBeEnabled();
    });

    it('shows error for invalid name format', async () => {
      const { container } = await renderRoleForm({ name: 'InvalidName', displayName: 'Test' });
      await expect.element(q(container, 'p.text-error')).toBeInTheDocument();
      expect(container.textContent).toContain('lowercase');
    });

    it('shows error for name starting with number', async () => {
      const { container } = await renderRoleForm({ name: '1invalid', displayName: 'Test' });
      await expect.element(q(container, 'p.text-error')).toBeInTheDocument();
      expect(container.textContent).toContain('start with a letter');
    });

    it('accepts valid name format', async () => {
      const { container } = await renderRoleForm({ name: 'validrole', displayName: 'Test' });
      // Should not have error text
      const error = q(container, 'p.text-error');
      expect(error).toBeNull();
    });

    it('accepts name with dashes and numbers', async () => {
      const { container } = await renderRoleForm({ name: 'self-hosters-2', displayName: 'Test' });
      const error = q(container, 'p.text-error');
      expect(error).toBeNull();
    });
  });

  describe('saving state', () => {
    it('disables inputs when saving', async () => {
      const { container } = await renderRoleForm({
        name: 'test',
        displayName: 'Test',
        saving: true
      });
      await expect.element(q(container, '#name')).toBeDisabled();
      await expect.element(q(container, '#displayName')).toBeDisabled();
      await expect.element(q(container, '#description')).toBeDisabled();
      await expect.element(q(container, '#pingable')).toBeDisabled();
    });

    it('disables submit button when saving', async () => {
      const { container } = await renderRoleForm({
        name: 'test',
        displayName: 'Test',
        saving: true
      });
      await expect.element(q(container, 'button[type="submit"]')).toBeDisabled();
    });
  });
});
