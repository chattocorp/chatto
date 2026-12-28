/** Draft v1 GenUI documents. Builders return plain JSON and have no runtime dependencies. */
export interface GenUIDocument {
  version: 1;
  root: GenUIComponent;
}
export interface GenUIAction {
  id: string;
  /** Validate and send all enabled fields of the enclosing form. */
  submit?: true;
  data?: Record<string, unknown>;
}
interface Layout {
  children: GenUIComponent[];
  gap?: 'none' | 'small' | 'medium' | 'large';
}
export interface GenUIStack extends Layout {
  type: 'stack';
}
export interface GenUIRow extends Layout {
  type: 'row';
}
/** A named group that preserves the enclosing form scope. */
export interface GenUISection extends Layout {
  type: 'section';
  title: string;
  description?: string;
}
export interface GenUIActions {
  type: 'actions';
  children: GenUIButton[];
}
/** Ordered alternatives with an optional final non-submit button. */
export interface GenUIFieldGroup {
  type: 'fieldGroup';
  label: string;
  children: (GenUITextField | GenUIButton)[];
}
export interface GenUIForm extends Layout {
  type: 'form';
  id: string;
}
interface Field {
  name: string;
  label: string;
  description?: string;
  placeholder?: string;
  value?: string;
  required?: boolean;
  disabled?: boolean;
  minLength?: number;
  maxLength?: number;
  error?: string;
}
export interface GenUIInput extends Field {
  type: 'input';
}
export interface GenUITextarea extends Field {
  type: 'textarea';
  rows?: number;
}
export type GenUITextField = GenUIInput | GenUITextarea;
type Selection = Pick<Field, 'name' | 'label' | 'description' | 'error' | 'required' | 'disabled'>;
export interface GenUIChoice extends Selection {
  type: 'choice';
  options: { value: string; label: string }[];
  appearance?: 'radio' | 'select';
  /** Stable option ID or the empty string for no selection. */
  value?: string;
}
export interface GenUICheckbox extends Selection {
  type: 'checkbox';
  /** Checked fields send 'true'. Unchecked fields send the empty string. */
  value?: 'true' | '';
}
export type GenUIField = GenUITextField | GenUIChoice | GenUICheckbox;
export interface GenUIBadge {
  type: 'badge';
  label: string;
  tone?: 'neutral' | 'info' | 'success' | 'warning' | 'danger';
}
export interface GenUIKeyValueList {
  type: 'keyValueList';
  items: { label: string; value: string }[];
}
/** Omit both numbers for an operation with unknown progress. */
export type GenUIProgress = { type: 'progress'; label: string } & (
  { value: number; max: number } | { value?: never; max?: never }
);
export interface GenUIText {
  type: 'text';
  text: string;
  variant?: 'body' | 'heading' | 'muted' | 'code';
}
export interface GenUIButton {
  type: 'button';
  label: string;
  action: GenUIAction;
  variant?: 'default' | 'primary' | 'danger' | 'quiet';
  icon?: 'plus';
  disabled?: boolean;
}
export interface GenUIMeter {
  type: 'meter';
  label: string;
  value: number;
  max: number;
}
export interface GenUIDivider {
  type: 'divider';
}
export type GenUIComponent =
  | GenUIStack
  | GenUIRow
  | GenUISection
  | GenUIFieldGroup
  | GenUIActions
  | GenUIForm
  | GenUIField
  | GenUIText
  | GenUIButton
  | GenUIProgress
  | GenUIBadge
  | GenUIKeyValueList
  | GenUIMeter
  | GenUIDivider;

/** Compose a document or use the same objects directly. Validation runs at the wire boundary. */
export const ui = {
  document: (root: GenUIComponent): GenUIDocument => ({ version: 1, root }),
  form: (id: string, ...children: GenUIComponent[]): GenUIForm => ({ type: 'form', id, children }),
  badge: (label: string, tone: GenUIBadge['tone'] = 'neutral'): GenUIBadge => ({
    type: 'badge',
    label,
    tone
  }),
  keyValueList: (...items: GenUIKeyValueList['items']): GenUIKeyValueList => ({
    type: 'keyValueList',
    items
  }),
  progress: (label: string, amount?: { value: number; max: number }): GenUIProgress =>
    amount ? { type: 'progress', label, ...amount } : { type: 'progress', label },
  choice: (
    name: string,
    label: string,
    options: GenUIChoice['options'],
    settings: Omit<GenUIChoice, 'name' | 'label' | 'options' | 'type'> = {}
  ): GenUIChoice => ({ ...settings, type: 'choice', name, label, options }),
  checkbox: (
    name: string,
    label: string,
    settings: Omit<GenUICheckbox, 'name' | 'label' | 'type'> = {}
  ): GenUICheckbox => ({ ...settings, type: 'checkbox', name, label }),
  input: (
    name: string,
    label: string,
    options: Omit<Field, 'name' | 'label'> = {}
  ): GenUIInput => ({ ...options, type: 'input', name, label }),
  textarea: (
    name: string,
    label: string,
    options: Omit<GenUITextarea, 'type' | 'name' | 'label'> = {}
  ): GenUITextarea => ({ ...options, type: 'textarea', name, label }),
  section: (title: string, ...children: GenUIComponent[]): GenUISection => ({
    type: 'section',
    title,
    children
  }),
  actions: (...children: GenUIButton[]): GenUIActions => ({ type: 'actions', children }),
  fieldGroup: (label: string, ...children: GenUIFieldGroup['children']): GenUIFieldGroup => ({
    type: 'fieldGroup',
    label,
    children
  }),
  heading: (text: string): GenUIText => ({ type: 'text', variant: 'heading', text }),
  stack: (...children: GenUIComponent[]): GenUIStack => ({ type: 'stack', children }),
  row: (...children: GenUIComponent[]): GenUIRow => ({ type: 'row', children }),
  text: (text: string, variant?: GenUIText['variant']): GenUIText => ({
    type: 'text',
    text,
    ...(variant === undefined ? {} : { variant })
  }),
  button: (
    label: string,
    action: GenUIAction,
    options: Pick<GenUIButton, 'variant' | 'disabled' | 'icon'> = {}
  ): GenUIButton => ({ ...options, type: 'button', label, action }),
  meter: (label: string, options: Omit<GenUIMeter, 'label' | 'type'>): GenUIMeter => ({
    ...options,
    type: 'meter',
    label
  }),
  divider: (): GenUIDivider => ({ type: 'divider' })
};

const utf8 = new TextEncoder();
function object(v: unknown): v is Record<string, unknown> {
  return typeof v === 'object' && v !== null && !Array.isArray(v);
}
function only(v: Record<string, unknown>, ...keys: string[]) {
  return Object.keys(v).every((k) => keys.includes(k));
}
function oneOf(value: unknown, ...variants: string[]) {
  return value === undefined || (typeof value === 'string' && variants.includes(value));
}
function label(v: unknown, limit = 128) {
  return (
    typeof v === 'string' &&
    Array.from(v).length <= limit &&
    Array.from(v).some(
      (c) =>
        c > ' ' &&
        /[^\u007f-\u00a0\u1680\u2000-\u200d\u2028\u2029\u202f\u205f\u3000\ufeff]/u.test(c)
    )
  );
}

function identifier(v: unknown): v is string {
  return typeof v === 'string' && /^[a-zA-Z][a-zA-Z0-9_-]{0,63}$/.test(v);
}
function integer(v: unknown, min: number, max: number): v is number {
  return typeof v === 'number' && Number.isInteger(v) && v >= min && v <= max;
}
function boundedText(v: unknown, limit: number) {
  return v === undefined || (typeof v === 'string' && Array.from(v).length <= limit);
}
function validSelection(n: Record<string, unknown>) {
  if (
    !label(n.label) ||
    !boundedText(n.description, 512) ||
    !boundedText(n.error, 512) ||
    (n.disabled !== undefined && typeof n.disabled !== 'boolean') ||
    (n.required !== undefined && typeof n.required !== 'boolean')
  )
    return false;
  const keys = ['type', 'name', 'label', 'description', 'error', 'disabled', 'required', 'value'];
  if (n.type === 'checkbox') return only(n, ...keys) && oneOf(n.value, '', 'true');
  if (
    !only(n, ...keys, 'options', 'appearance') ||
    !oneOf(n.appearance, 'radio', 'select') ||
    !Array.isArray(n.options) ||
    !integer(n.options.length, 1, 20)
  )
    return false;
  const ids = new Set<string>();
  for (const o of n.options) {
    if (
      !object(o) ||
      !only(o, 'label', 'value') ||
      !label(o.label) ||
      !identifier(o.value) ||
      ids.has(o.value)
    )
      return false;
    ids.add(o.value);
  }
  return (
    n.value === undefined || n.value === '' || (typeof n.value === 'string' && ids.has(n.value))
  );
}

function validField(n: Record<string, unknown>) {
  const line = n.type === 'input';
  const cap = line ? 1024 : 8000;
  const max = n.maxLength === undefined ? cap : n.maxLength;
  return (
    only(
      n,
      'type',
      'name',
      'label',
      'description',
      'placeholder',
      'value',
      'required',
      'disabled',
      'minLength',
      'maxLength',
      'error',
      'rows'
    ) &&
    label(n.label) &&
    boundedText(n.description, 512) &&
    boundedText(n.error, 512) &&
    boundedText(n.placeholder, 256) &&
    (n.disabled === undefined || typeof n.disabled === 'boolean') &&
    (n.required === undefined || typeof n.required === 'boolean') &&
    (n.rows === undefined || (!line && integer(n.rows, 2, 16))) &&
    integer(max, 1, cap) &&
    (n.minLength === undefined || integer(n.minLength, 0, max)) &&
    boundedText(n.value, max) &&
    (typeof n.value !== 'string' || !(line ? /[\r\n]/ : /\r/).test(n.value))
  );
}

/** Walk layout children only. Opaque action data never defines controls. */
export function visitGenUI(
  node: GenUIComponent,
  visit: (node: GenUIComponent, form?: GenUIForm) => void,
  form?: GenUIForm
) {
  visit(node, form);
  if ('children' in node)
    for (const child of node.children) visitGenUI(child, visit, node.type === 'form' ? node : form);
}

export function isGenUIField(node: GenUIComponent): node is GenUIField {
  return (
    node.type === 'input' ||
    node.type === 'textarea' ||
    node.type === 'choice' ||
    node.type === 'checkbox'
  );
}

/** Empty optional fields are valid. Lengths count Unicode code points. */
export function genUIFieldError(field: GenUIField, value: string) {
  if (field.type === 'choice' || field.type === 'checkbox') {
    if (!value) return field.required ? 'required' : undefined;
    const valid =
      field.type === 'choice' ? field.options.some((o) => o.value === value) : value === 'true';
    return valid ? undefined : 'invalid';
  }
  const max = field.maxLength ?? (field.type === 'input' ? 1024 : 8000);
  if (!value.isWellFormed() || (field.type === 'input' ? /[\r\n]/ : /\r/).test(value))
    return 'invalid';
  if (Array.from(value).length > max) return 'long';
  if (field.required && !label(value, max)) return 'required';
  if (value && Array.from(value).length < (field.minLength ?? 0)) return 'short';
}

/** Validate the exact, complete set before sending or accepting a submission. */
export function validGenUISubmission(form: GenUIForm, values: Record<string, string>) {
  let bytes = 0;
  const remaining = new Set(Object.keys(values));
  let valid = true;
  visitGenUI(form, (field) => {
    if (!isGenUIField(field) || field.disabled) return;
    const value = values[field.name];
    if (
      !remaining.delete(field.name) ||
      typeof value !== 'string' ||
      genUIFieldError(field, value)
    ) {
      valid = false;
      return;
    }
    bytes += utf8.encode(field.name).length + utf8.encode(value).length;
  });
  return valid && !remaining.size && bytes <= 32768;
}

function jsonValue(v: unknown, depth = 0): boolean {
  if (depth > 64) return false;
  if (typeof v === 'string') return v.isWellFormed();
  if (typeof v === 'number') return Number.isFinite(v);
  if (v === null || typeof v === 'boolean') return true;
  if (Array.isArray(v)) return v.every((child) => jsonValue(child, depth + 1));
  return (
    object(v) &&
    (Object.getPrototypeOf(v) === Object.prototype || Object.getPrototypeOf(v) === null) &&
    Object.entries(v).every(
      ([key, child]) => key.isWellFormed() && (child === undefined || jsonValue(child, depth + 1))
    )
  );
}

// Match the compact Go encoding used for the action data limit.
function dataBytes(data: unknown) {
  let negativeZeros = 0;
  const json = JSON.stringify(data, (_, v: unknown) => {
    if (Object.is(v, -0)) negativeZeros++;
    return v;
  });
  return (
    negativeZeros +
    utf8.encode(
      json.replace(
        /[<>&\u2028\u2029]/gu,
        (c) => '\\u' + c.charCodeAt(0).toString(16).padStart(4, '0')
      )
    ).length
  );
}

/** CSP-safe validation against schema/genui/v1, including semantic and total tree limits. */
function valid(doc: unknown): doc is GenUIDocument {
  if (!object(doc) || !only(doc, 'version', 'root') || doc.version !== 1) return false;
  const ids = new Set<string>();
  let count = 0;
  const forms = new Set<string>();
  function component(n: unknown, depth: number, fields?: Set<string>): boolean {
    if (!object(n) || depth > 8 || ++count > 100) return false;
    switch (n.type) {
      case 'choice':
      case 'checkbox':
      case 'input':
      case 'textarea':
        if (!fields || fields.size >= 32 || !identifier(n.name) || fields.has(n.name)) return false;
        fields.add(n.name);
        return n.type === 'choice' || n.type === 'checkbox' ? validSelection(n) : validField(n);
      case 'actions':
        return (
          only(n, 'type', 'children') &&
          Array.isArray(n.children) &&
          n.children.length > 0 &&
          n.children.every(
            (child) =>
              object(child) && child.type === 'button' && component(child, depth + 1, fields)
          )
        );
      case 'fieldGroup':
        return (
          only(n, 'type', 'children', 'label') &&
          label(n.label) &&
          Array.isArray(n.children) &&
          n.children.length > 0 &&
          n.children.every(
            (child, i, list) =>
              object(child) &&
              (child.type === 'input' ||
                child.type === 'textarea' ||
                (child.type === 'button' &&
                  i > 0 &&
                  i === list.length - 1 &&
                  object(child.action) &&
                  child.action.submit === undefined)) &&
              component(child, depth + 1, fields)
          )
        );
      case 'section':
      case 'form':
      case 'stack':
      case 'row':
        if (n.type === 'section' && (!label(n.title) || !boundedText(n.description, 512)))
          return false;
        if (n.type === 'form') {
          if (fields || !identifier(n.id) || forms.has(n.id) || forms.size >= 4) return false;
          forms.add(n.id);
          fields = new Set();
        }
        return (
          only(
            n,
            'type',
            'children',
            'gap',
            ...(n.type === 'form' ? ['id'] : n.type === 'section' ? ['title', 'description'] : [])
          ) &&
          oneOf(n.gap, 'none', 'small', 'medium', 'large') &&
          Array.isArray(n.children) &&
          n.children.length > 0 &&
          n.children.every((child) => component(child, depth + 1, fields))
        );
      case 'divider':
        return only(n, 'type');
      case 'text':
        return (
          only(n, 'type', 'text', 'variant') &&
          typeof n.text === 'string' &&
          n.text.length > 0 &&
          Array.from(n.text).length <= 4096 &&
          oneOf(n.variant, 'body', 'heading', 'muted', 'code')
        );
      case 'badge':
        return (
          only(n, 'type', 'label', 'tone') &&
          label(n.label) &&
          oneOf(n.tone, 'neutral', 'info', 'success', 'warning', 'danger')
        );
      case 'keyValueList':
        return (
          only(n, 'type', 'items') &&
          Array.isArray(n.items) &&
          integer(n.items.length, 1, 20) &&
          n.items.every(
            (i) =>
              object(i) &&
              only(i, 'label', 'value') &&
              label(i.label) &&
              typeof i.value === 'string' &&
              i.value.length > 0 &&
              boundedText(i.value, 512)
          )
        );
      case 'progress':
      case 'meter':
        if (n.type === 'progress' && n.value === undefined)
          return only(n, 'type', 'label') && label(n.label);
        return (
          only(n, 'type', 'label', 'value', 'max') &&
          label(n.label) &&
          typeof n.value === 'number' &&
          typeof n.max === 'number' &&
          n.value >= 0 &&
          n.max > 0 &&
          n.value <= n.max
        );
      case 'button': {
        const a = n.action;
        if (
          !object(a) ||
          !only(a, 'id', 'data', 'submit') ||
          (a.submit !== undefined && (!fields || a.submit !== true)) ||
          typeof a.id !== 'string' ||
          !/^[a-zA-Z0-9_-]{1,64}$/.test(a.id) ||
          ids.has(a.id)
        )
          return false;
        ids.add(a.id);
        return (
          only(n, 'type', 'label', 'action', 'variant', 'disabled', 'icon') &&
          label(n.label) &&
          oneOf(n.variant, 'default', 'primary', 'danger', 'quiet') &&
          oneOf(n.icon, 'plus') &&
          (n.disabled === undefined || typeof n.disabled === 'boolean') &&
          (a.data === undefined || (object(a.data) && dataBytes(a.data) <= 2048))
        );
      }
      default:
        return false;
    }
  }
  return component(doc.root, 1);
}

export type GenUIValidation =
  | { ok: true; document: GenUIDocument }
  | { ok: false; error: 'invalid_document' | 'unsupported_version' | 'limit_exceeded' };
/** Validate ordinary objects or received JSON text. Never include private data in errors. */
export function validateGenUI(input: unknown): GenUIValidation {
  try {
    if (typeof input !== 'string' && !jsonValue(input))
      return { ok: false, error: 'invalid_document' };
    const json = typeof input === 'string' ? input : JSON.stringify(input);
    if (utf8.encode(json).length > 32768) return { ok: false, error: 'limit_exceeded' };
    const doc: unknown = JSON.parse(json);
    if (object(doc) && typeof doc.version === 'number' && doc.version !== 1)
      return { ok: false, error: 'unsupported_version' };
    if (jsonValue(doc) && valid(doc)) return { ok: true, document: doc };
  } catch {
    /* Malformed JSON or non-serializable input. */
  }
  return { ok: false, error: 'invalid_document' };
}

/** Find the enclosing form only for an explicit submit button. */
export function genUISubmitForm(document: GenUIDocument, actionId: string): GenUIForm | undefined {
  let target: GenUIForm | undefined;
  visitGenUI(document.root, (node, form) => {
    if (node.type === 'button' && node.action.id === actionId && node.action.submit) target = form;
  });
  return target;
}

/** Stable within one message. Changing the field type resets its local value. */
export function genUIFieldKey(form: GenUIForm, field: GenUIField) {
  return [form.id, field.type, field.name].join('/');
}

/** Collect enabled inputs only. Empty edits override defaults. */
export function genUIValues(form: GenUIForm, edits?: ReadonlyMap<string, string>) {
  const values = new Map<string, string>();
  visitGenUI(form, (field) => {
    if (isGenUIField(field) && !field.disabled)
      values.set(field.name, edits?.get(genUIFieldKey(form, field)) ?? field.value ?? '');
  });
  return Object.fromEntries(values);
}
