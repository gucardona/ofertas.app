const CONNECTORS = new Set(["de", "da", "do", "das", "dos", "com", "para", "e", "em", "a", "o"]);

/** The words of a topic name worth requiring in a deal title: no connectors, no one-letter words, each once (ignoring case). */
export function nameWords(name: string): string[] {
  const seen = new Set<string>();
  return name
    .split(/\s+/)
    .filter((w) => w.length > 1 && !CONNECTORS.has(w.toLowerCase()))
    .filter((w) => !seen.has(w.toLowerCase()) && seen.add(w.toLowerCase()));
}
