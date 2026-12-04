import { Database, FileJson2, Pencil, Plus, Search, Server, Trash2, Users } from 'lucide-react';
import { useCallback, useEffect, useState, type FormEvent } from 'react';
import { api, errorMessage, type Rule, type RuleInput, type Source, type SourceInput, type UserInput } from '../lib/api';
import type { User } from '../types';
import { sourceTypeLabels } from '../types';
import { Button } from '../components/ui/button';
import { Dialog } from '../components/ui/dialog';
import { Empty, ErrorNotice, Loading, SuccessNotice } from '../components/ui/feedback';

type Section = 'sources' | 'rules' | 'accounts';
type Row = Source | Rule | User;
const metadata = {
  sources: { title: '数据源管理', subtitle: '配置受治理的数据库连接，流程在阶段中引用数据源。', icon: Database, singular: '数据源' },
  rules: { title: '审核规则', subtitle: '按数据库方言维护规则，流程中的每个阶段独立选择审核规则。', icon: FileJson2, singular: '规则集' },
  accounts: { title: '账号管理', subtitle: '创建团队账号与维护资料，管理角色和流程资格分别分配。', icon: Users, singular: '账号' },
};
const emptyUser: UserInput = { username: '', real_name: '', email: '', department: '', password: '' };
const emptySource: SourceInput = { source: '', idc: '', db_type: 0, is_query: 2, ip: '', port: 3306, username: '', password: '', auth_database: '', environment_tag: '', is_production: false };

function rowID(row: Row) { return 'source_id' in row ? row.source_id : 'id' in row ? row.id : row.username; }
function rowName(row: Row) { return 'source' in row ? row.source : 'name' in row ? row.name : row.real_name || row.username; }

export function Catalog({ section, onChanged }: { section: Section; onChanged: () => Promise<void> }) {
  const meta = metadata[section];
  const [rows, setRows] = useState<Row[]>([]);
  const [query, setQuery] = useState('');
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [success, setSuccess] = useState('');
  const [editor, setEditor] = useState<{ row?: Row } | null>(null);
  const [deleting, setDeleting] = useState<Row | null>(null);
  const [busy, setBusy] = useState(false);
  const load = useCallback(async () => {
    setLoading(true); setError('');
    try { setRows((section === 'sources' ? await api.sources() : section === 'rules' ? await api.rules() : await api.users()) ?? []); }
    catch (failure) { setError(errorMessage(failure)); }
    finally { setLoading(false); }
  }, [section]);
  useEffect(() => { void load(); }, [load]);
  const matching = rows.filter(row => JSON.stringify(row).toLowerCase().includes(query.toLowerCase()));

  async function saved() { await load(); await onChanged(); setSuccess(`${meta.singular}已保存。`); }
  async function remove() {
    if (!deleting) return;
    setBusy(true); setError('');
    try {
      if (section === 'sources') await api.deleteSource((deleting as Source).source_id);
      else if (section === 'rules') await api.deleteRule((deleting as Rule).id);
      else await api.deleteUser((deleting as User).username);
      setDeleting(null); await saved(); setSuccess(`${meta.singular}已删除。`);
    } catch (failure) { setError(errorMessage(failure)); }
    finally { setBusy(false); }
  }

  return <>
    <div className="page-heading"><div><div className="eyebrow">GOVERNANCE / {section.toUpperCase()}</div><h1>{meta.title}</h1><p>{meta.subtitle}</p></div><Button onClick={() => { setEditor({}); setError(''); setSuccess(''); }}><Plus size={15} />添加{meta.singular}</Button></div>
    {error && !deleting && <ErrorNotice message={error} retry={() => void load()} />}{success && <SuccessNotice>{success}</SuccessNotice>}
    <div className="panel"><div className="table-toolbar"><div className="search-control"><Search size={15} /><input value={query} onChange={event => setQuery(event.target.value)} placeholder={`搜索${meta.singular}…`} aria-label={`搜索${meta.singular}`} /></div><span className="muted text-xs">{rows.length} 条记录</span></div>
      {loading ? <Loading /> : !matching.length ? <Empty icon={<meta.icon size={25} />} title={query ? '没有匹配的记录' : `暂无${meta.singular}`} description={query ? '尝试调整搜索条件。' : `添加${meta.singular}后即可在流程中配置对应的资源和参与人。`}><Button variant="outline" onClick={() => setEditor({})}><Plus size={14} />添加{meta.singular}</Button></Empty> : <div className="table-scroll"><table className="data-table"><thead><tr><th>{meta.singular}名称</th><th>{section === 'sources' ? '连接与用途' : section === 'rules' ? '适用方言' : '资料与角色'}</th><th className="text-right!">操作</th></tr></thead><tbody>{matching.map(row => <tr key={rowID(row)}><td><div className="flex items-center gap-3"><span className="flow-icon"><meta.icon size={18} /></span><span><span className="flow-name">{rowName(row)}</span><span className="flow-description">{section === 'accounts' ? (row as User).username : section === 'sources' ? (row as Source).source_id : `规则 #${(row as Rule).id}`}</span></span></div></td><td>{section === 'sources' ? <><div className="table-primary">{sourceTypeLabels[(row as Source).db_type]} · {(row as Source).ip}:{(row as Source).port}</div><div className="muted text-xs mt-1">{['变更', '只读查询', '读写'][(row as Source).is_query]} · {(row as Source).environment_tag || (row as Source).idc || '未标注环境'}{(row as Source).has_password ? ' · 已配置凭据' : ''}</div></> : section === 'rules' ? <span className="badge badge-indigo">{(row as Rule).dialect}</span> : <><div className="table-primary">{(row as User).department || '未设置部门'} · {(row as User).role === 'admin' ? '管理员' : '普通成员'}</div><div className="muted text-xs mt-1">{(row as User).email || '未设置邮箱'}</div></>}</td><td><div className="row-actions"><Button variant="ghost" size="icon" aria-label={`编辑 ${rowName(row)}`} onClick={() => setEditor({ row })}><Pencil size={15} /></Button><Button variant="ghost" size="icon" aria-label={`删除 ${rowName(row)}`} onClick={() => { setDeleting(row); setError(''); }}><Trash2 size={15} /></Button></div></td></tr>)}</tbody></table></div>}
      <div className="table-footer"><span>共 {matching.length} 条记录</span><span>操作由管理角色授权</span></div>
    </div>
    {section === 'sources' && <div className="notice mt-5"><Server size={15} />连接凭据只写入服务端，保存后不回显密码。数据源不绑定单一流程，阶段按需引用。</div>}
    {editor && <CatalogEditor key={`${section}-${editor.row ? rowID(editor.row) : 'new'}`} section={section} row={editor.row} onClose={() => setEditor(null)} onSaved={saved} />}
    <Dialog open={Boolean(deleting)} onOpenChange={open => !open && !busy && setDeleting(null)} title={`删除${meta.singular}`} description={`确认删除「${deleting ? rowName(deleting) : ''}」？服务端会阻止删除仍被流程或有效授权引用的资源。`}><div className="px-6 pb-3">{error && <ErrorNotice message={error} />}</div><div className="dialog-footer justify-end!"><Button variant="outline" onClick={() => setDeleting(null)} disabled={busy}>取消</Button><Button variant="destructive" disabled={busy} onClick={remove}>{busy ? '正在删除…' : '确认删除'}</Button></div></Dialog>
  </>;
}

function CatalogEditor({ section, row, onClose, onSaved }: { section: Section; row?: Row; onClose: () => void; onSaved: () => Promise<void> }) {
  const [user, setUser] = useState<UserInput>(() => row && section === 'accounts' ? { ...emptyUser, ...(row as User) } : { ...emptyUser });
  const [source, setSource] = useState<SourceInput>(() => row && section === 'sources' ? { ...emptySource, ...(row as Source), password: '' } : { ...emptySource });
  const [ruleName, setRuleName] = useState(row && section === 'rules' ? (row as Rule).name : '');
  const [dialect, setDialect] = useState(row && section === 'rules' ? (row as Rule).dialect : 'mysql');
  const [ruleJSON, setRuleJSON] = useState(row && section === 'rules' ? JSON.stringify((row as Rule).audit_role ?? {}, null, 2) : '{}');
  const [definition, setDefinition] = useState(row && section === 'rules' && (row as Rule).definition ? JSON.stringify((row as Rule).definition, null, 2) : '');
  const [pgDatabase, setPGDatabase] = useState(() => String((source.connection?.postgres as Record<string, unknown> | undefined)?.database ?? ''));
  const [sslMode, setSSLMode] = useState(() => String((source.connection?.postgres as Record<string, unknown> | undefined)?.ssl_mode ?? 'require'));
  const [redisMode, setRedisMode] = useState(() => String((source.connection?.redis as Record<string, unknown> | undefined)?.mode ?? 'standalone'));
  const [error, setError] = useState('');
  const [saving, setSaving] = useState(false);
  const meta = metadata[section];
  function setType(db_type: number) { setSource({ ...source, db_type, port: [3306, 5432, 27017, 6379, 9030][db_type], connection: undefined }); }
  function objectJSON(text: string, label: string) {
    let value: unknown;
    try { value = JSON.parse(text); } catch { throw new Error(`${label}不是有效的 JSON。`); }
    if (!value || typeof value !== 'object' || Array.isArray(value)) throw new Error(`${label}必须是 JSON 对象。`);
    return value as Record<string, unknown>;
  }
  async function submit(event: FormEvent) {
    event.preventDefault(); setSaving(true); setError('');
    try {
      if (section === 'accounts') {
        const input: UserInput = { username: user.username.trim(), real_name: user.real_name.trim(), email: user.email.trim(), department: user.department.trim(), ...(user.password ? { password: user.password } : {}) };
        await api.saveUser(input, row ? (row as User).username : undefined);
      } else if (section === 'sources') {
        const input: SourceInput = { source: source.source.trim(), idc: source.idc.trim(), db_type: source.db_type, is_query: source.is_query, ip: source.ip.trim(), port: source.port, username: source.username.trim(), auth_database: source.auth_database?.trim(), environment_tag: source.environment_tag?.trim(), is_production: source.is_production, ...(source.password ? { password: source.password } : {}), ...(source.ca_file ? { ca_file: source.ca_file } : {}), ...(source.cert ? { cert: source.cert } : {}), ...(source.key_file ? { key_file: source.key_file } : {}) };
        if (source.db_type === 1) input.connection = { kind: 'postgres', postgres: { address: input.ip, port: input.port, database: pgDatabase.trim(), ssl_mode: sslMode } };
        if (source.db_type === 2) input.connection = { kind: 'mongodb', mongodb: { address: input.ip, port: input.port, auth_db: input.auth_database || 'admin' } };
        if (source.db_type === 3) input.connection = { kind: 'redis', redis: { address: input.ip, port: input.port, mode: redisMode } };
        await api.saveSource(input, row ? (row as Source).source_id : undefined);
      } else {
        const input: RuleInput = { name: ruleName.trim(), dialect, audit_role: objectJSON(ruleJSON, '审核规则') };
        if (definition.trim()) input.definition = objectJSON(definition, '结构化规则定义');
        await api.saveRule(input, row ? (row as Rule).id : undefined);
      }
      await onSaved(); onClose();
    } catch (failure) { setError(errorMessage(failure)); }
    finally { setSaving(false); }
  }
  return <Dialog open onOpenChange={open => !open && !saving && onClose()} title={`${row ? '编辑' : '添加'}${meta.singular}`} description={section === 'sources' ? '配置连接与使用范围，凭据只写入、不回显。' : section === 'accounts' ? '新账号默认为普通成员。管理角色和业务资格需分别分配。' : '使用当前引擎的规则字段配置。服务端校验方言与规则定义。'} wide={section !== 'accounts'}>
    <form onSubmit={submit}><div className="editor-scroll">{error && <ErrorNotice message={error} />}
      {section === 'accounts' && <><div className="field"><label htmlFor="account-user">账号</label><input id="account-user" required maxLength={50} disabled={Boolean(row)} value={user.username} onChange={event => setUser({ ...user, username: event.target.value })} autoComplete="off" /></div><div className="field"><label htmlFor="account-name">姓名</label><input id="account-name" required maxLength={50} value={user.real_name} onChange={event => setUser({ ...user, real_name: event.target.value })} /></div><div className="field"><label htmlFor="account-email">邮箱</label><input id="account-email" type="email" maxLength={50} value={user.email} onChange={event => setUser({ ...user, email: event.target.value })} /></div><div className="field"><label htmlFor="account-dept">部门</label><input id="account-dept" maxLength={50} value={user.department} onChange={event => setUser({ ...user, department: event.target.value })} /></div><div className="field"><label htmlFor="account-password">{row ? '新密码（留空保持）' : '初始密码'}</label><input id="account-password" type="password" required={!row} minLength={12} maxLength={128} autoComplete="new-password" value={user.password ?? ''} onChange={event => setUser({ ...user, password: event.target.value })} /></div></>}
      {section === 'sources' && <><div className="form-grid"><div className="field"><label htmlFor="source-name">数据源名称</label><input id="source-name" required maxLength={50} value={source.source} onChange={event => setSource({ ...source, source: event.target.value })} /></div><div className="field"><label htmlFor="source-type">引擎</label><select id="source-type" value={source.db_type} onChange={event => setType(Number(event.target.value))}>{Object.entries(sourceTypeLabels).map(([value, name]) => <option key={value} value={value}>{name}</option>)}</select></div><div className="field"><label htmlFor="source-host">主机 / 地址</label><input id="source-host" required maxLength={200} placeholder="127.0.0.1" value={source.ip} onChange={event => setSource({ ...source, ip: event.target.value })} /></div><div className="field"><label htmlFor="source-port">端口</label><input id="source-port" required type="number" min={1} max={65535} value={source.port} onChange={event => setSource({ ...source, port: Number(event.target.value) })} /></div><div className="field"><label htmlFor="source-user">连接账号</label><input id="source-user" maxLength={50} autoComplete="off" value={source.username} onChange={event => setSource({ ...source, username: event.target.value })} /></div><div className="field"><label htmlFor="source-password">{row ? '连接密码（留空保持）' : '连接密码'}</label><input id="source-password" type="password" autoComplete="new-password" value={source.password ?? ''} onChange={event => setSource({ ...source, password: event.target.value })} /></div><div className="field"><label htmlFor="source-scope">使用范围</label><select id="source-scope" value={source.is_query} onChange={event => setSource({ ...source, is_query: Number(event.target.value) })}><option value={0}>变更</option><option value={1}>只读查询</option><option value={2}>读写</option></select></div><div className="field"><label htmlFor="source-idc">环境 / 机房</label><input id="source-idc" maxLength={50} value={source.idc} onChange={event => setSource({ ...source, idc: event.target.value })} /></div><div className="field"><label htmlFor="source-tag">环境标签</label><input id="source-tag" maxLength={32} placeholder="production / test" value={source.environment_tag ?? ''} onChange={event => setSource({ ...source, environment_tag: event.target.value })} /></div>
        {source.db_type === 1 && <><div className="field"><label htmlFor="source-pgdb">连接数据库</label><input id="source-pgdb" required value={pgDatabase} onChange={event => setPGDatabase(event.target.value)} /></div><div className="field"><label htmlFor="source-ssl">SSL 模式</label><select id="source-ssl" value={sslMode} onChange={event => setSSLMode(event.target.value)}><option value="require">require</option><option value="verify-full">verify-full</option><option value="disable">disable</option></select></div></>}
        {source.db_type === 2 && <div className="field"><label htmlFor="source-authdb">MongoDB 认证库</label><input id="source-authdb" placeholder="admin" value={source.auth_database ?? ''} onChange={event => setSource({ ...source, auth_database: event.target.value })} /></div>}
        {source.db_type === 3 && <div className="field"><label htmlFor="source-redis">Redis 连接模式</label><select id="source-redis" value={redisMode} onChange={event => setRedisMode(event.target.value)}><option value="standalone">standalone</option><option value="cluster">cluster</option><option value="proxy">proxy</option></select></div>}
      </div><label className="check-line"><input type="checkbox" checked={source.is_production} onChange={event => setSource({ ...source, is_production: event.target.checked })} />生产数据源</label><details className="mt-5"><summary className="text-xs cursor-pointer">TLS 证书配置（可选）</summary><p className="field-hint mt-2 mb-3">证书只写入、不回显。留空保留已有配置；客户端证书与私钥必须成对填写。</p><div className="field"><label htmlFor="source-ca">CA 证书 PEM</label><textarea id="source-ca" rows={3} className="font-mono!" spellCheck={false} value={source.ca_file ?? ''} onChange={event => setSource({ ...source, ca_file: event.target.value })} /></div><div className="field"><label htmlFor="source-cert">客户端证书 PEM</label><textarea id="source-cert" rows={3} className="font-mono!" spellCheck={false} value={source.cert ?? ''} onChange={event => setSource({ ...source, cert: event.target.value })} /></div><div className="field"><label htmlFor="source-key">客户端私钥 PEM</label><textarea id="source-key" rows={3} className="font-mono!" spellCheck={false} value={source.key_file ?? ''} onChange={event => setSource({ ...source, key_file: event.target.value })} /></div></details></>}
      {section === 'rules' && <><div className="form-grid"><div className="field"><label htmlFor="rule-name">规则集名称</label><input id="rule-name" value={ruleName} onChange={event => setRuleName(event.target.value)} maxLength={100} required /></div><div className="field"><label htmlFor="rule-dialect">数据库方言</label><select id="rule-dialect" value={dialect} onChange={event => setDialect(event.target.value)}>{['mysql', 'postgres', 'mongodb', 'redis', 'doris'].map(value => <option key={value}>{value}</option>)}</select></div></div><div className="field"><label htmlFor="rule-json">审核规则 JSON</label><textarea id="rule-json" className="font-mono!" rows={12} value={ruleJSON} onChange={event => setRuleJSON(event.target.value)} spellCheck={false} required /><p className="field-hint">空对象表示使用引擎默认策略。字段按对应方言的审核引擎契约填写，MongoDB / Redis 规则使用其命名空间。</p></div>{dialect === 'mongodb' && <div className="field"><label htmlFor="rule-definition">结构化规则定义（可选）</label><textarea id="rule-definition" className="font-mono!" rows={6} value={definition} onChange={event => setDefinition(event.target.value)} spellCheck={false} /></div>}</>}
    </div><div className="dialog-footer justify-end!"><Button variant="outline" onClick={onClose} disabled={saving}>取消</Button><Button type="submit" disabled={saving}>{saving ? '正在保存…' : '保存'}</Button></div></form>
  </Dialog>;
}
