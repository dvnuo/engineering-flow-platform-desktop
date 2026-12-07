// The theme and language the page is drawn in.

import { type Settings } from '../api';
import { langForTag, systemLang, type Lang } from '../i18n';
import { set, state } from './core';

const darkQuery = window.matchMedia('(prefers-color-scheme: dark)');

/** The member's choice of theme and language, as the settings hold it ('' follows the system). */
type Look = Pick<Settings, 'theme' | 'language'>;

const lookKey = 'efp.look';

/**
 * The look last applied, kept on this computer so that the app starts in it:
 * the splash shows before the settings are read, and should not flash light
 * for a member who works dark, or speak another language than theirs.
 */
function keptLook(): Look {
  try {
    const kept: unknown = JSON.parse(localStorage.getItem(lookKey) ?? 'null');
    if (kept && typeof kept === 'object') {
      const { theme, language } = kept as Record<string, unknown>;
      if (typeof theme === 'string' && typeof language === 'string') return { theme, language };
    }
  } catch {
    // Nothing usable kept: follow the system.
  }
  return { theme: '', language: '' };
}

let look: Look = keptLook();

export function applyAppearance(next: Look) {
  look = { theme: next.theme, language: next.language };
  // The main window keeps it: a window of one conversation does not hear of
  // a change made in Settings, and could keep an old look.
  if (!state.single) {
    try {
      localStorage.setItem(lookKey, JSON.stringify(look));
    } catch {
      // The look is applied all the same; only the next start may differ.
    }
  }
  // A saved choice is one of the app's language codes ("zh" from the first
  // version reads as Simplified); nothing saved follows the system.
  const lang: Lang = langForTag(look.language) ?? systemLang();
  const dark = look.theme === 'dark' || (look.theme !== 'light' && darkQuery.matches);
  document.documentElement.dataset.theme = dark ? 'dark' : 'light';
  document.documentElement.lang = lang;
  set({ lang, dark });
}

darkQuery.addEventListener('change', () => applyAppearance(look));

// Before anything is drawn: the look the app had when it was last used.
applyAppearance(look);
