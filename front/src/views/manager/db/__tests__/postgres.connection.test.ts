import { describe, expect, it } from 'vitest';
import type { Source } from '@/apis/db';
import { connectionProblem, sourceForm, sourcePayload } from '../connection';

describe('PostgreSQL connection contract', () => {
  it('uses the explicit database and TLS mode without legacy fields', () => {
    const source = {
      db_type: 1,
      ip: 'stale',
      port: 1,
      connection: {
        kind: 'postgres',
        postgres: {
          address: 'pg.internal',
          port: 5432,
          database: 'business',
          ssl_mode: 'verify-full',
        },
      },
    } as Source;
    const form = sourceForm(source, 'postgres');
    expect(form.ip).toBe('pg.internal');
    expect(form.pgDatabase).toBe('business');
    expect(form.pgSSLMode).toBe('verify-full');
    expect(sourcePayload(form, 'postgres')).toMatchObject({
      connection: source.connection,
    });
    expect(sourcePayload(form, 'postgres')).not.toHaveProperty('ip');
    expect(sourcePayload(form, 'postgres')).not.toHaveProperty('port');
    expect(connectionProblem(form, 'postgres', 'zh_CN')).toBe('');
  });
  it('requires reconfiguration of old PostgreSQL sources', () => {
    const form = sourceForm(
      { db_type: 1, ip: 'old', port: 5432 } as Source,
      'postgres',
    );
    expect(form.ip).toBe('');
    expect(form.pgDatabase).toBe('');
    expect(connectionProblem(form, 'postgres', 'zh_CN')).not.toBe('');
  });
  it('rejects URI credentials and connection keyword injection', () => {
    const form = sourceForm({ db_type: 1 } as Source, 'postgres');
    Object.assign(form, {
      pgDatabase: 'business',
      pgSSLMode: 'disable',
      port: 5432,
    });
    for (const ip of [
      'postgres://user:secret@host/db',
      'host user=other',
      'host/db',
    ]) {
      expect(connectionProblem({ ...form, ip }, 'postgres', 'en_US')).not.toBe(
        '',
      );
    }
  });
});
