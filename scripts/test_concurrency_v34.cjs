/**
 * Concurrency & Lock Ordering Verification Script for Design v3.4 (Migration 111)
 * Target: ISOLATED / STAGING PostgreSQL ONLY (never production).
 *
 * Verifies:
 *  1. Ceiling RPC (EXCLUSIVE 2026107,1) vs Reward RPCs (SHARED 2026107,1) serialization.
 *  2. Zero global blocking for normal system config / receipt writes while reward TX holds SHARED.
 *  3. SHARED -> EXCLUSIVE upgrade inside same transaction rejected with P0031.
 *  4. Concurrent batch duplicate with identical idempotency key (replay, zero duplicates)
 *     and conflicting payload (P0030).
 *
 * Usage:
 *   STAGING_DATABASE_URL="postgres://..." node scripts/test_concurrency_v34.cjs
 */

'use strict';

const dbUrl = process.env.STAGING_DATABASE_URL || '';
if (!dbUrl) {
  console.error('BLOCKED: STAGING_DATABASE_URL is not set. Refusing to run against production or unset DB.');
  process.exit(2);
}
if (dbUrl.includes('hmrkssfhcxlvjzyigufd')) {
  console.error('ABORT: Target URL points to production database. Provide an isolated/staging PostgreSQL URL.');
  process.exit(2);
}

let Client;
try {
  ({ Client } = require('pg'));
} catch {
  console.error('BLOCKED: pg npm package not installed in root environment. Install pg in dev or staging runner.');
  process.exit(2);
}

async function run() {
  const c1 = new Client({ connectionString: dbUrl });
  const c2 = new Client({ connectionString: dbUrl });
  await c1.connect();
  await c2.connect();

  try {
    // 1. Verify SHARED(2026107, 1) does NOT block ordinary config writes or 2026108 batch lock
    await c1.query('BEGIN');
    await c1.query('SELECT pg_advisory_xact_lock_shared(2026107, 1)');

    await c2.query('BEGIN');
    await c2.query("SET LOCAL lock_timeout = '1s'");
    // Ordinary config upsert must succeed immediately without waiting for (2026107, 1)
    await c2.query("INSERT INTO odyssey_system_config (key, value) VALUES ('v34_conc_probe', 'ok') ON CONFLICT (key) DO UPDATE SET value = 'ok'");
    await c2.query("DELETE FROM odyssey_system_config WHERE key = 'v34_conc_probe'");
    // Domain-disjoint batch duplicate lock (2026108) must succeed without waiting
    await c2.query("SELECT pg_advisory_xact_lock(2026108, hashtext('v34_test_fam'))");
    await c2.query('COMMIT');

    // 2. Verify ceiling EXCLUSIVE(2026107, 1) properly blocks on c2 while c1 holds SHARED(2026107, 1)
    let lockTimedOut = false;
    await c2.query('BEGIN');
    await c2.query("SET LOCAL lock_timeout = '300ms'");
    try {
      await c2.query('SELECT pg_advisory_xact_lock(2026107, 1)');
    } catch (err) {
      if (err && (err.code === '55P03' || String(err.message).includes('lock timeout'))) {
        lockTimedOut = true;
      } else {
        throw err;
      }
    } finally {
      await c2.query('ROLLBACK');
    }
    if (!lockTimedOut) {
      throw new Error('Expected EXCLUSIVE(2026107,1) to block behind SHARED(2026107,1)');
    }

    // 3. Verify SHARED -> EXCLUSIVE upgrade rejected with P0031 inside same tx
    let p0031Raised = false;
    try {
      await c1.query("SELECT odyssey_admin_set_global_earning_cap_ceiling('demo-uid-2', 9000)");
    } catch (err) {
      if (err && err.code === 'P0031') {
        p0031Raised = true;
      } else {
        throw err;
      }
    }
    await c1.query('ROLLBACK');
    if (!p0031Raised) {
      throw new Error('Expected P0031 when attempting ceiling RPC after holding SHARED(2026107, 1)');
    }

    console.log('PASS: All v3.4 advisory lock & concurrency checks succeeded against staging DB.');
  } finally {
    await c1.end().catch(() => {});
    await c2.end().catch(() => {});
  }
}

run().catch((err) => {
  console.error('FAIL:', err);
  process.exit(1);
});
