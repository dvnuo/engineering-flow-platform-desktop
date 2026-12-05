// The kind of computer the app runs on, where the page has to know.

/**
 * Whether this is a Mac. A Mac keeps its own title bar and window buttons,
 * finds lor under another name and keeps secrets in the keychain. In
 * `npm run dev`, ?os=mac shows the page as a Mac would.
 */
export const isMac =
  /^Mac/i.test(navigator.platform) ||
  (import.meta.env.DEV && new URLSearchParams(location.search).get('os') === 'mac');
