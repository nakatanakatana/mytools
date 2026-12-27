import { beforeEach, describe, expect, it } from 'vitest';
import { dictionaries, setLanguageMode, t } from './i18n';

describe('i18n store', () => {
  beforeEach(() => {
    setLanguageMode('ja');
  });

  it('has matching non-empty keys across ja and en dictionaries', () => {
    const jaKeys = Object.keys(dictionaries.ja).sort();
    const enKeys = Object.keys(dictionaries.en).sort();
    expect(enKeys).toEqual(jaKeys);

    for (const key of jaKeys as (keyof typeof dictionaries.ja)[]) {
      expect(dictionaries.ja[key].trim().length).toBeGreaterThan(0);
      expect(dictionaries.en[key].trim().length).toBeGreaterThan(0);
    }
  });

  it('switches translations reactively between ja and en', () => {
    setLanguageMode('ja');
    expect(t('nav.home')).toBe('ホーム');
    expect(t('timeline.newNotes', { count: 3 })).toBe('新しい投稿 3 件');

    setLanguageMode('en');
    expect(t('nav.home')).toBe('Home');
    expect(t('timeline.newNotes', { count: 3 })).toBe('3 new posts');
  });
});
