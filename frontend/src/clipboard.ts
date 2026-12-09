// What the page puts on the clipboard itself: text, formatted text beside its
// plain form, and a PNG picture. A file goes there through Go (store/take.ts).

export async function copyText(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    const area = document.createElement('textarea');
    area.value = text;
    area.style.position = 'fixed';
    area.style.opacity = '0';
    document.body.appendChild(area);
    area.select();
    const ok = document.execCommand('copy');
    area.remove();
    return ok;
  }
}

/**
 * Formatted text with its plain form: a document, a mail or a spreadsheet
 * takes the first, a plain editor the second. Where the clipboard takes only
 * text, the plain form alone.
 */
export async function copyFormatted(html: string, text: string): Promise<boolean> {
  try {
    await navigator.clipboard.write([
      new ClipboardItem({
        'text/html': new Blob([html], { type: 'text/html' }),
        'text/plain': new Blob([text], { type: 'text/plain' }),
      }),
    ]);
    return true;
  } catch {
    return copyText(text);
  }
}

/**
 * A PNG picture. The clipboard is asked at once, within the click, and given
 * the picture when it is drawn: WebKit takes one no other way. An engine that
 * takes no promise is given the picture itself.
 */
export async function copyPicture(png: Promise<Blob>): Promise<void> {
  png.catch(() => undefined); // it is awaited below either way
  try {
    await navigator.clipboard.write([new ClipboardItem({ 'image/png': png })]);
  } catch {
    const drawn = await png;
    await navigator.clipboard.write([new ClipboardItem({ 'image/png': drawn })]);
  }
}
