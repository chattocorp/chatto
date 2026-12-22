import { describe, expect, it } from 'vitest';
import { readGutterEnabled, readServerConfig } from './frontendConfig';

function documentWith(head: string): Document {
  return new DOMParser().parseFromString(`<html><head>${head}</head></html>`, 'text/html');
}

describe('readGutterEnabled', () => {
  it('enables the gutter without a server setting', () => {
    expect(readGutterEnabled(undefined)).toBe(true);
    expect(readGutterEnabled(documentWith(''))).toBe(true);
  });

  it('follows the setting of the serving server', () => {
    expect(readGutterEnabled(documentWith('<meta name="chatto-gutter" content="false">'))).toBe(
      false
    );
    expect(readGutterEnabled(documentWith('<meta name="chatto-gutter" content="true">'))).toBe(
      true
    );
  });
});

describe('readServerConfig', () => {
  it('defaults to an empty unlocked list without valid entries', () => {
    expect(readServerConfig(undefined)).toEqual({ origins: [], locked: false });
    expect(
      readServerConfig(documentWith('<meta name="chatto-servers-locked" content="true">'))
    ).toEqual({ origins: [], locked: false });
  });

  it('keeps canonical HTTPS origins in deployment order', () => {
    const doc = documentWith(`
      <meta name="chatto-servers" content="https://B.example:443/,invalid,http://a.example,https://b.example,https://a.example:8080,https://A.example:9090,https://user@c.example">
      <meta name="chatto-servers-locked" content="true">
    `);
    expect(readServerConfig(doc)).toEqual({
      origins: ['https://b.example', 'https://a.example:8080'],
      locked: true
    });
  });
});
