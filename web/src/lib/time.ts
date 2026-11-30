/** How long ago an ISO timestamp was, in short pt-BR: "agora", "há 12 min", "há 3 h", "há 2 d". */
export function since(iso: string, now = Date.now()): string {
  const min = Math.floor((now - Date.parse(iso)) / 60_000);
  if (min < 1) return "agora";
  if (min < 60) return `há ${min} min`;
  if (min < 24 * 60) return `há ${Math.floor(min / 60)} h`;
  return `há ${Math.floor(min / (24 * 60))} d`;
}
