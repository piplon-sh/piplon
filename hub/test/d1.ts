// A stand-in for a D1 binding, backed by node:sqlite, with the migrations
// applied. Enough of the D1 API for the hub: prepare, bind, first, all,
// run, batch.

import { readFileSync, readdirSync } from "node:fs";
import { join } from "node:path";
import { DatabaseSync, type SQLInputValue } from "node:sqlite";
import type { DB, Stmt } from "../src/db";

class FakeStmt implements Stmt {
  constructor(
    private readonly db: DatabaseSync,
    readonly sql: string,
    readonly values: SQLInputValue[] = [],
  ) {}
  bind(...values: unknown[]): Stmt {
    return new FakeStmt(this.db, this.sql, values.map((v) => (typeof v === "boolean" ? Number(v) : v)) as SQLInputValue[]);
  }
  async first<T>(): Promise<T | null> {
    return (this.db.prepare(this.sql).get(...this.values) as T | undefined) ?? null;
  }
  async all<T>(): Promise<{ results: T[] }> {
    return { results: this.db.prepare(this.sql).all(...this.values) as T[] };
  }
  async run(): Promise<unknown> {
    return this.runSync();
  }
  runSync() {
    const s = this.db.prepare(this.sql);
    return /\bRETURNING\b/i.test(this.sql) ? s.all(...this.values) : s.run(...this.values);
  }
}

export class FakeD1 implements DB {
  readonly sqlite = new DatabaseSync(":memory:");
  constructor() {
    const dir = join(import.meta.dirname, "..", "migrations");
    for (const f of readdirSync(dir).sort()) this.sqlite.exec(readFileSync(join(dir, f), "utf8"));
  }
  prepare(sql: string): Stmt {
    return new FakeStmt(this.sqlite, sql);
  }
  async batch(statements: Stmt[]): Promise<unknown[]> {
    this.sqlite.exec("BEGIN");
    try {
      const out = statements.map((s) => (s as FakeStmt).runSync());
      this.sqlite.exec("COMMIT");
      return out;
    } catch (e) {
      this.sqlite.exec("ROLLBACK");
      throw e;
    }
  }
  exec(sql: string) {
    this.sqlite.exec(sql);
  }
}
