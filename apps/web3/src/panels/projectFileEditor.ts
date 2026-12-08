export const PROJECT_FILE_EDITOR_MAX_BYTES = 1024 * 1024;

/** Encode editor text once and enforce the same byte ceiling as the file preview. */
export function encodeProjectFileText(text: string): Uint8Array {
  const bytes = new TextEncoder().encode(text);
  if (bytes.byteLength > PROJECT_FILE_EDITOR_MAX_BYTES) {
    throw new Error('文本超过 1 MiB，无法保存。请缩短文本后再试。');
  }
  return bytes;
}
