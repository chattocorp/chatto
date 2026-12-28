// @vitest-environment node
// Conformance consumer for the draft contract. Keep Ajv out of browser bundles.
import { readFileSync } from 'node:fs';
import { Ajv2020 } from 'ajv/dist/2020.js';
import { validateGenUI, ui, validGenUISubmission } from './genui.js';
import { expect, test } from 'vitest';

function read(name: string) {
  return readFileSync(new URL(`../../../schema/genui/v1/${name}.json`, import.meta.url), 'utf8');
}

const schema = new Ajv2020({ ownProperties: true }).compile(JSON.parse(read('document.schema')));

function object(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

// The server checks duplicate keys and UTF-8 before delivery. Check the
// remaining input limits before Ajv follows recursive component references.
function bounded(value: unknown, depth = 0): boolean {
  if (depth > 64) return false;
  if (typeof value === 'number') return Number.isFinite(value);
  if (typeof value === 'object' && value !== null) {
    return Object.values(value).every((child) => bounded(child, depth + 1));
  }
  return true;
}

// Match encoding/json's compact string escaping when measuring opaque data.
function dataBytes(data: unknown) {
  let negativeZeros = 0;
  const json = JSON.stringify(data, (_, value: unknown) => {
    if (Object.is(value, -0)) negativeZeros++;
    return value;
  });
  return (
    negativeZeros +
    Buffer.byteLength(
      json.replace(
        /[<>&\u2028\u2029]/gu,
        (c) => '\\u' + c.charCodeAt(0).toString(16).padStart(4, '0')
      )
    )
  );
}

function accepts(raw: string) {
  const reference = conforms(raw);
  expect(validateGenUI(raw).ok).toBe(reference);
  return reference;
}
function conforms(raw: string) {
  if (Buffer.byteLength(raw) > 32768) return false;
  let doc: unknown;
  try {
    doc = JSON.parse(raw);
  } catch {
    return false;
  }
  if (!bounded(doc) || !object(doc) || doc.version !== 1) return false;
  let count = 0;
  function collect(node: unknown, depth: number): boolean {
    if (depth > 8 || count >= 100 || !object(node)) return false;
    count++;
    return (
      !Array.isArray(node.children) || node.children.every((child) => collect(child, depth + 1))
    );
  }
  if (!collect(doc.root, 1) || !schema(doc)) return false;
  const ids = new Set<string>();
  const forms = new Set<string>();
  function check(node: unknown, fields?: Set<string>): boolean {
    if (!object(node)) return false;
    if (node.type === 'form') {
      if (fields || forms.size >= 4 || typeof node.id !== 'string' || forms.has(node.id))
        return false;
      forms.add(node.id);
      fields = new Set<string>();
    }
    if (node.type === 'fieldGroup' && Array.isArray(node.children)) {
      for (const [i, child] of node.children.entries()) {
        if (
          object(child) &&
          child.type === 'button' &&
          (i === 0 ||
            i !== node.children.length - 1 ||
            !object(child.action) ||
            child.action.submit)
        )
          return false;
      }
    }
    if (node.type === 'choice' && Array.isArray(node.options)) {
      const values = node.options.map((o) => o.value);
      if (new Set(values).size !== values.length || (node.value && !values.includes(node.value)))
        return false;
    }
    if (
      node.type === 'input' ||
      node.type === 'textarea' ||
      node.type === 'choice' ||
      node.type === 'checkbox'
    ) {
      if (!fields || fields.size >= 32 || typeof node.name !== 'string' || fields.has(node.name))
        return false;
      fields.add(node.name);
      if (
        typeof node.maxLength === 'number' &&
        (Number(node.minLength ?? 0) > node.maxLength ||
          Array.from(String(node.value ?? '')).length > node.maxLength)
      )
        return false;
    }
    if (
      (node.type === 'meter' || node.type === 'progress') &&
      Number(node.value) > Number(node.max)
    )
      return false;
    if (node.type === 'button') {
      const action = node.action;
      if (!object(action) || typeof action.id !== 'string' || ids.has(action.id)) return false;
      if (action.submit !== undefined && !fields) return false;
      ids.add(action.id);
      if (action.data !== undefined && dataBytes(action.data) > 2048) return false;
    }
    return !Array.isArray(node.children) || node.children.every((child) => check(child, fields));
  }
  return check(doc.root);
}

for (const name of ['poll-voting', 'poll-results']) {
  test(name, () => expect(accepts(read('examples/' + name))).toBe(true));
}

for (const [name, doc] of Object.entries(JSON.parse(read('invalid')))) {
  test(name, () => expect(accepts(JSON.stringify(doc))).toBe(false));
}

type Case = { name: string; template: string; repeat?: string; count?: number; valid: boolean };
for (const name of ['poll-create', 'poll-add-option', 'poll-errors', 'feedback', 'selection']) {
  test(name, () => {
    const raw = read('examples/' + name);
    expect(conforms(raw)).toBe(true);
    expect(validateGenUI(raw).ok).toBe(true);
  });
}
for (const suite of ['cases', 'forms']) {
  const cases: Case[] = JSON.parse(read(suite));
  for (const { name, template, repeat = '', count = 0, valid } of cases) {
    test(name, () => {
      const raw = template.replaceAll('@', repeat.repeat(count));
      expect(conforms(raw)).toBe(valid);
      expect(validateGenUI(raw).ok).toBe(valid);
    });
  }
}

test('selection submits exact option IDs and checkbox strings', () => {
  const form = ui.form(
    'review',
    ui.choice('day', 'Day', [{ label: 'Monday', value: 'mon' }]),
    ui.checkbox('agree', 'Agree', { required: true })
  );
  expect(validGenUISubmission(form, { day: 'mon', agree: 'true' })).toBe(true);
  expect(validGenUISubmission(form, { day: '', agree: 'true' })).toBe(true);
  expect(validGenUISubmission(form, { day: 'Monday', agree: 'true' })).toBe(false);
  expect(validGenUISubmission(form, { day: 'mon', agree: '' })).toBe(false);
  expect(validGenUISubmission(form, { day: 'mon', agree: 'on' })).toBe(false);
});
