import { ClipboardSetText } from '../wailsjs/runtime/runtime'

// WebKitGTK refuses navigator.clipboard inside Wails (NotAllowedError), so the
// native Wails clipboard goes first; the browser APIs remain for `npm run dev`.
export async function copyText(text: string): Promise<void> {
  try {
    if (await ClipboardSetText(text)) return
  } catch {
    // No Wails runtime: plain browser.
  }
  try {
    await navigator.clipboard.writeText(text)
    return
  } catch {
    // Fall through to the legacy copy.
  }
  const input = document.createElement('textarea')
  input.value = text
  input.style.position = 'fixed'
  input.style.opacity = '0'
  document.body.append(input)
  input.select()
  const copied = document.execCommand('copy')
  input.remove()
  if (!copied) throw new Error('No se pudo copiar al portapapeles')
}
