import { describe, expect, it } from 'vitest';
import { topicFallbackTitle } from './topicTitle';

describe('topicFallbackTitle', () => {
  it('uses the first non-empty line without leading Markdown marks', () => {
    expect(topicFallbackTitle('\n## Release   plans\nMore text')).toBe('Release plans');
    expect(topicFallbackTitle('> - quoted item')).toBe('quoted item');
    expect(topicFallbackTitle('1. First step')).toBe('First step');
  });

  it('shortens a long first line', () => {
    const title = topicFallbackTitle('x'.repeat(120));
    expect([...title]).toHaveLength(80);
    expect(title.endsWith('…')).toBe(true);
  });

  it('names a topic without body text', () => {
    expect(topicFallbackTitle('')).toBe('Untitled topic');
    expect(topicFallbackTitle('  \n # ')).toBe('Untitled topic');
  });
});
