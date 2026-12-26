// @vitest-environment node
// Conformance consumer for the draft contract. Keep Ajv out of browser bundles.
import { readFileSync } from 'node:fs';
import { Ajv2020 } from 'ajv/dist/2020.js';
import { validateGenUI } from './genui.js';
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
  const nodes: Record<string, unknown>[] = [];
  function collect(node: unknown, depth: number): boolean {
    if (depth > 8 || nodes.length >= 100 || !object(node)) return false;
    nodes.push(node);
    return (
      !Array.isArray(node.children) || node.children.every((child) => collect(child, depth + 1))
    );
  }
  if (!collect(doc.root, 1) || !schema(doc)) return false;
  const ids = new Set<string>();
  for (const node of nodes) {
    if (node.type === 'meter' && Number(node.value) > Number(node.max)) return false;
    if (node.type === 'button') {
      const action = node.action;
      if (!object(action) || typeof action.id !== 'string' || ids.has(action.id)) return false;
      ids.add(action.id);
      if (action.data !== undefined && dataBytes(action.data) > 2048) return false;
    }
  }
  return true;
}

for (const name of ['poll-voting', 'poll-results']) {
  test(name, () => expect(accepts(read('examples/' + name))).toBe(true));
}

for (const [name, doc] of Object.entries(JSON.parse(read('invalid')))) {
  test(name, () => expect(accepts(JSON.stringify(doc))).toBe(false));
}

const cases: { name: string; template: string; repeat: string; count: number; valid: boolean }[] =
  JSON.parse(read('cases'));
for (const { name, template, repeat, count, valid } of cases) {
  test(name, () => expect(accepts(template.replaceAll('@', repeat.repeat(count)))).toBe(valid));
}
