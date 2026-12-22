// The part of the D1 API the hub uses. A D1Database binding satisfies it,
// and so does the SQLite-backed double the tests use.

export interface Stmt {
  bind(...values: unknown[]): Stmt;
  first<T = Record<string, unknown>>(): Promise<T | null>;
  all<T = Record<string, unknown>>(): Promise<{ results: T[] }>;
  run(): Promise<unknown>;
}

export interface DB {
  prepare(sql: string): Stmt;
  batch(statements: Stmt[]): Promise<unknown[]>;
}

export interface Env {
  DB: DB;
  /** Bearer token for /v1/admin, a Worker secret. */
  ADMIN_TOKEN?: string;
  /** Salt for the hash of a client IP, a Worker secret. */
  IP_SALT?: string;
}
