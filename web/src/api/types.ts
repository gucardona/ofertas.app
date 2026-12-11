// Mirrors the API contract. Money is always in cents.

export interface User {
  id: number;
  name: string;
  email: string;
}

export interface Me {
  user: User;
  /** Only the first account ever is an administrator. */
  is_admin: boolean;
}

/** A person with an account, as the administrator sees them in Ajustes. */
export interface Person {
  id: number;
  name: string;
  email: string;
  is_admin: boolean;
  created_at: string;
}

/** A deal that matched a topic. Price 0 means unknown. */
export interface Deal {
  id: number;
  title: string;
  store: string;
  url: string;
  price_cents: number;
  old_price_cents: number;
  coupon: string;
  first_seen_at: string;
  /** When the deal was found to have ended (Promobit said so); null while not known. */
  ended_at: string | null;
  sources: string[];
  topic: { id: number; name: string };
  hidden: boolean;
}

export interface DealsResponse {
  deals: Deal[];
  review_count: number;
}

export type DealStatus = "confirmed" | "review";

/** What the person wants to hear about. `max_price_cents` null means no ceiling and `min_price_cents` null no floor. */
export interface TopicInput {
  name: string;
  path: string;
  max_price_cents: number | null;
  min_price_cents: number | null;
  urgent: boolean;
  paused: boolean;
  all: string[];
  any: string[];
  none: string[];
}

export interface Topic extends TopicInput {
  id: number;
}

export interface Source {
  id: number;
  kind: "telegram" | "promobit";
  name: string;
  handle: string;
  enabled: boolean;
  last_fetch_at: string | null;
  last_error: string;
  deals_30d: number;
  exclusive_30d: number;
}

export interface Settings {
  digest_enabled: boolean;
  digest_hour: number;
  /** Where the digest goes; empty means the account e-mail. */
  digest_to: string;
  account_email: string;
  /** The caller's own ntfy code (a secret); null when they have none. */
  push_topic: string | null;
  ntfy_server: string;
  review_calls_today: number;
  review_daily_cap: number;
  digest_configured: boolean;
  /** Days an ended deal stays in the caller's list; 0 means never hide it. */
  ended_ttl_days: number;
}

/** The fetch loop, as GET /api/collect returns it. The times are null until the first round ends. */
export interface Collect {
  enabled: boolean;
  running: boolean;
  /** Whether the administrator paused the fetches. */
  paused: boolean;
  /** Minutes between two rounds. */
  interval_minutes: number;
  last_run_at: string | null;
  next_run_at: string | null;
}

/** Whether Claude is reviewing the deals under review, as GET /api/review returns it. */
export interface Review {
  /** "cap": today's calls are used up; "plan_limit": Claude stopped answering (the plan's usage limit). */
  state: "ok" | "cap" | "plan_limit";
  /** When Claude comes back; null when unknown or while it works. */
  resumes_at: string | null;
  calls_today: number;
  daily_cap: number;
}
