/** Visible label for the command shortcut on the current desktop platform. */
export const commandShortcutLabel = /^Mac/i.test(globalThis.navigator?.platform ?? '')
  ? '⌘K'
  : 'Ctrl+K';
