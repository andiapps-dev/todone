// Safari's speech recognizer needs a reloaded page for its second use (see SayPanel). A reload is a visible
// flash, so a plain "Listening…" screen is painted before the reload and again as the new page starts, and
// removed once the voice panel is up. It is only decoration: nothing depends on it.

const ID = 'voice-cover';

export function showVoiceCover(): void {
  if (typeof document === 'undefined' || document.getElementById(ID)) return;
  const el = document.createElement('div');
  el.id = ID;
  el.setAttribute('role', 'status');
  el.textContent = 'Listening…';
  document.body.appendChild(el);
}

/** After the next two frames, so the panel underneath has been painted first. */
export function hideVoiceCover(): void {
  if (typeof document === 'undefined') return;
  requestAnimationFrame(() => requestAnimationFrame(() => document.getElementById(ID)?.remove()));
}
