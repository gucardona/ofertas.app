// Mirrors the API contract. Money is always in cents.

export interface User {
  id: number;
  name: string;
  email: string;
}

export interface Me {
  user: User;
}
