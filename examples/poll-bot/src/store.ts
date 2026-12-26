import { DatabaseSync } from 'node:sqlite';
import { apply, type Poll } from './poll.ts';

export class DatabaseMismatch extends Error {
  constructor() {
    super('Use a separate poll database for each server and bot.');
  }
}

export class Store {
  private db: DatabaseSync;

  constructor(path: string, owner: string) {
    this.db = new DatabaseSync(path);
    this.db.exec(`
      CREATE TABLE IF NOT EXISTS identity (id INTEGER PRIMARY KEY, owner TEXT NOT NULL);
      CREATE TABLE IF NOT EXISTS polls (
        message TEXT PRIMARY KEY, room TEXT NOT NULL, request TEXT UNIQUE NOT NULL,
        state TEXT NOT NULL, dirty INTEGER NOT NULL
      );
      CREATE TABLE IF NOT EXISTS setups (
        message TEXT PRIMARY KEY, room TEXT NOT NULL, request TEXT UNIQUE NOT NULL,
        creator TEXT NOT NULL, options INTEGER NOT NULL DEFAULT 2, cancelled INTEGER NOT NULL DEFAULT 0
      );
      CREATE TABLE IF NOT EXISTS handled (
        id TEXT PRIMARY KEY, message TEXT REFERENCES polls(message) ON DELETE CASCADE
      );
    `);
    this.db.prepare('INSERT OR IGNORE INTO identity VALUES (1, ?)').run(owner);
    if (this.db.prepare('SELECT owner FROM identity').get()?.owner !== owner) {
      this.db.close();
      throw new DatabaseMismatch();
    }
  }

  close() {
    this.db.close();
  }
  hasRequest(request: string) {
    return !!this.db
      .prepare('SELECT 1 FROM polls WHERE request = ? UNION SELECT 1 FROM setups WHERE request = ?')
      .get(request, request);
  }
  add(room: string, message: string, request: string, poll: Poll, dirty: boolean) {
    this.db
      .prepare('INSERT INTO polls VALUES (?,?,?,?,?)')
      .run(message, room, request, JSON.stringify(poll), Number(dirty));
  }
  start(room: string, message: string, request: string, creator: string) {
    this.db
      .prepare('INSERT INTO setups (room,message,request,creator) VALUES (?,?,?,?)')
      .run(room, message, request, creator);
  }
  setup(message: string, room: string) {
    const row = this.db
      .prepare('SELECT * FROM setups WHERE message=? AND room=?')
      .get(message, room);
    if (row)
      return {
        request: String(row.request),
        creator: String(row.creator),
        count: Number(row.options),
        cancelled: !!row.cancelled
      };
  }
  addOption(message: string) {
    this.db
      .prepare('UPDATE setups SET options=options+1 WHERE message=? AND options<10')
      .run(message);
  }
  cancel(message: string) {
    this.db.prepare('UPDATE setups SET cancelled=1 WHERE message=?').run(message);
  }
  finish(message: string) {
    this.db.prepare('DELETE FROM setups WHERE message=?').run(message);
  }
  targets() {
    return this.db
      .prepare('SELECT room,message FROM polls UNION SELECT room,message FROM setups')
      .all()
      .map((row) => ({ roomId: String(row.room), messageId: String(row.message) }));
  }
  remove(message: string) {
    this.finish(message);
    this.db.prepare('DELETE FROM polls WHERE message=?').run(message);
  }
  read(message: string, room: string) {
    const row = this.db
      .prepare('SELECT state,dirty FROM polls WHERE message=? AND room=?')
      .get(message, room);
    if (row) return { poll: JSON.parse(String(row.state)) as Poll, dirty: !!row.dirty };
  }
  setDirty(message: string, dirty: boolean) {
    this.db.prepare('UPDATE polls SET dirty=? WHERE message=?').run(Number(dirty), message);
  }

  // Commit the duplicate guard and the new tally together before the network write.
  record(message: string, poll: Poll, id: string, userId: string, action: string) {
    this.db.exec('BEGIN IMMEDIATE');
    try {
      const inserted = this.db
        .prepare('INSERT OR IGNORE INTO handled VALUES (?,?)')
        .run(id, message);
      const changes = inserted.changes ? apply(poll, userId, action) : [];
      if (changes.length)
        this.db
          .prepare('UPDATE polls SET state=?,dirty=1 WHERE message=?')
          .run(JSON.stringify(poll), message);
      this.db.exec('COMMIT');
      return changes;
    } catch (error) {
      this.db.exec('ROLLBACK');
      throw error;
    }
  }
}
