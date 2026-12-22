import { describe, expect, it } from 'vitest';
import { validateSidebarLink } from './sidebarLink.js';

describe('sidebar link write validation', () => {
  it.each([
    '/',
    '/docs with spaces?q=%',
    '/%ff',
    '/guide#anchor',
    'HTTP://example.org:8080',
    'https://例子.test/a b?x=%#ok',
    'https://host:65536/',
    'https://user:p%40ss@host',
    'https://[::1]:80',
    'https://[fe80::1%25en0]/',
    'https://host/a\\b'
  ])('accepts %s', (url) => {
    expect(validateSidebarLink('Docs', url).urlError).toBeUndefined();
  });

  it.each([
    '',
    'docs',
    '//host',
    '/\\host',
    '/a\tb',
    '/bad%',
    '/a?x=\\',
    'javascript:alert(1)',
    'mailto:info@example.org',
    'ftp://host',
    'http:host',
    'https:///host',
    'https://%',
    'https://invalid host',
    'https://host\\path',
    'https://host:abc',
    'https://%61',
    'https://host/#%',
    'https://bad user@host',
    'https://[bad]',
    'https://[::1%25a%0a]'
  ])('rejects %s', (url) => {
    expect(validateSidebarLink('Docs', url).urlError).toBe('invalid');
  });

  it('trims Unicode white space before checking the byte limits', () => {
    const label = 'é'.repeat(40);
    const url = '/a' + 'é'.repeat(1023);
    expect(validateSidebarLink(' ' + label + '\u0085', '\t' + url + ' ')).toEqual({
      label,
      url,
      labelError: undefined,
      urlError: undefined
    });
    expect(validateSidebarLink('  ', url).labelError).toBe('required');
    expect(validateSidebarLink(label + 'a', url + 'a')).toMatchObject({
      labelError: 'tooLong',
      urlError: 'tooLong'
    });
  });
});
