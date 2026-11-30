/** The address only when it is an absolute http(s) URL, so a link built from scraped data can never run script or open a file. */
export function safeUrl(u: string | null | undefined): string | undefined {
  if (!u) return undefined;
  try {
    const { protocol } = new URL(u);
    return protocol === "http:" || protocol === "https:" ? u : undefined;
  } catch {
    return undefined;
  }
}
