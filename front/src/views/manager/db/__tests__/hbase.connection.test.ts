import { describe, expect, it } from 'vitest';
import type { Source } from '@/apis/db';
import { connectionProblem, sourceForm, sourcePayload } from '../connection';

const connection = {
  kind: 'hbase',
  hbase: {
    address: 'localhost',
    port: 9090,
    namespace: 'demo',
    probe_table: 'events',
    transport: 'buffered',
    protocol: 'binary',
    auth_mode: 'simple',
  },
} as const;
const source = {
  db_type: 5,
  ip: 'old',
  port: 8080,
  password: 'old',
  username: 'old',
  cert: 'old',
  is_query: 2,
  is_production: true,
  rule_id: 1,
  connection,
} as Source;
describe('HBase test gateway', () => {
  it('round trips only HBase settings and clears stale credentials', () => {
    const form = sourceForm(source, 'hbase');
    expect(connectionProblem(form, 'hbase', 'zh_CN')).toBe('');
    const payload = sourcePayload(form, 'hbase');
    expect(payload).toMatchObject({
      connection,
      username: '',
      password: '',
      cert: '',
      rule_id: 1,
      is_query: 1,
      is_production: false,
      environment_tag: 'test',
    });
    for (const key of [
      'ip',
      'port',
      'auth_database',
      'hbaseNamespace',
      'hbaseProbeTable',
    ])
      expect(payload).not.toHaveProperty(key);
    expect(sourcePayload(form, 'mysql')).not.toHaveProperty('hbaseNamespace');
  });
  it.each(['ddl', 'dml'] as const)(
    'keeps %s separate and requires rules but no approval on test',
    (access) => {
      const form = sourceForm(source, 'hbase');
      form.hbaseAccess = access;
      expect(connectionProblem(form, 'hbase', 'zh_CN')).toBe('');
      form.flow_id = 9;
      const payload = sourcePayload(form, 'hbase');
      expect(payload).toMatchObject({
        is_query: 0,
        flow_id: 0,
        rule_id: 1,
        connection: { hbase: { access } },
      });
      expect(sourceForm(payload, 'hbase').hbaseAccess).toBe(access);
      form.rule_id = 0;
      expect(connectionProblem(form, 'hbase', 'en_US')).not.toBe('');
    },
  );
  it('requires mTLS and a pinned cluster for Admin and preserves the production flag', () => {
    const form = sourceForm(source, 'hbase');
    form.hbaseAccess = 'admin';
    form.flow_id = 1;
    form.hbaseProbeTable = '';
    expect(connectionProblem(form, 'hbase', 'en_US')).not.toBe('');
    form.hbaseSecurity = 'production';
    expect(connectionProblem(form, 'hbase', 'en_US')).not.toBe('');
    form.hbaseCluster = 'cluster-1';
    form.flow_id = 0;
    expect(connectionProblem(form, 'hbase', 'en_US')).not.toBe('');
    form.flow_id = 1;
    expect(connectionProblem(form, 'hbase', 'en_US')).toBe('');
    const payload = sourcePayload(form, 'hbase');
    expect(payload).toMatchObject({
      environment_tag: 'production',
      is_production: true,
      is_query: 0,
      connection: {
        hbase: {
          access: 'admin',
          protocol: 'admin-v1',
          transport: 'mtls',
          auth_mode: 'kerberos',
          cluster_id: 'cluster-1',
          probe_table: '',
        },
      },
    });
    expect(sourceForm(payload, 'hbase')).toMatchObject({
      hbaseSecurity: 'production',
      hbaseCluster: 'cluster-1',
      hbaseAccess: 'admin',
    });
  });
  it('rejects missing gateway settings and system namespaces', () => {
    const form = sourceForm(source, 'hbase');
    for (const patch of [
      { port: 0 },
      { ip: 'host@other' },
      { hbaseNamespace: 'hbase' },
      { hbaseProbeTable: 'other:events' },
    ])
      expect(
        connectionProblem({ ...form, ...patch }, 'hbase', 'en_US'),
      ).not.toBe('');
  });
});
