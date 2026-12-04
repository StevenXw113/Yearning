import { ArrowRight, GitBranch, LockKeyhole, Search, Shield, ShieldCheck, Users } from 'lucide-react';
import { useState } from 'react';
import { api, errorMessage } from '../lib/api';
import type { Flow, Identity, Role, User } from '../types';
import { Button } from '../components/ui/button';
import { Dialog } from '../components/ui/dialog';
import { Empty, ErrorNotice, Loading, SuccessNotice } from '../components/ui/feedback';

export function Permissions({ me, users, flows, loading, reload, onFlows }: {
  me: Identity; users: User[]; flows: Flow[]; loading: boolean; reload: () => Promise<void>; onFlows: () => void;
}) {
  const admin = me.role === 'admin';
  const [query, setQuery] = useState('');
  const [change, setChange] = useState<{ user: User; role: Role } | null>(null);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const [success, setSuccess] = useState('');
  const matching = users.filter(user => `${user.username} ${user.real_name}`.toLowerCase().includes(query.toLowerCase()));

  async function saveRole() {
    if (!change) return;
    setSaving(true); setError('');
    try { await api.setRole(change.user.username, change.role); await reload(); setSuccess(`${change.user.real_name || change.user.username} 的管理角色已更新。`); setChange(null); }
    catch (failure) { setError(errorMessage(failure)); }
    finally { setSaving(false); }
  }

  return <>
    <div className="page-heading"><div><div className="eyebrow">GOVERNANCE / ACCESS</div><h1>{admin ? '权限与成员' : '我的授权'}</h1><p>管理角色负责平台配置，业务权限由流程中的明确身份授予。</p></div><span className="badge badge-neutral"><LockKeyhole size={13} />职责分离</span></div>
    <div className="permission-model">
      <div className="permission-column"><span className="permission-symbol"><Shield size={19} /></span><h3>管理角色</h3><p>管理员可管理流程模板与管理角色。</p><span className="text-xs muted">admin / member</span></div><div className="permission-separator"><ArrowRight size={19} /></div>
      <div className="permission-column"><span className="permission-symbol"><Users size={19} /></span><h3>流程成员</h3><p>显式加入流程后，才能提交对应申请。</p><span className="text-xs muted">按流程分配</span></div><div className="permission-separator"><ArrowRight size={19} /></div>
      <div className="permission-column"><span className="permission-symbol"><ShieldCheck size={19} /></span><h3>审批与执行</h3><p>提交时冻结参与人，按当前步骤授权。</p><span className="text-xs muted">审批、执行相互独立</span></div>
    </div>
    <div className="notice"><LockKeyhole size={17} /><span>管理员也需要流程成员资格才能提交申请；审批与执行权限以工单冻结的参与人为准。</span></div>
    {success && <SuccessNotice>{success}</SuccessNotice>}
    {error && !change && <ErrorNotice message={error} />}
    {admin ? <div className="panel"><div className="panel-heading"><div><h2>用户管理角色</h2><p>更改管理角色不会增加数据查询、工单审批或执行资格。</p></div><span className="badge badge-neutral">{users.length} 位用户</span></div><div className="table-toolbar"><div className="search-control"><Search size={16} /><input aria-label="搜索用户" placeholder="搜索姓名或账号…" value={query} onChange={event => setQuery(event.target.value)} /></div></div>
      {loading ? <Loading /> : !matching.length ? <Empty icon={<Users size={23} />} title="没有匹配的用户" description="尝试其他姓名或账号。" /> : <div className="table-scroll"><table className="data-table"><thead><tr><th>用户</th><th>管理角色</th><th>成员资格</th><th className="text-right!">操作</th></tr></thead><tbody>{matching.map(user => <tr key={user.username}><td><div className="flex items-center gap-3"><span className="avatar">{(user.real_name || user.username).slice(0, 1)}</span><div><div className="table-primary">{user.real_name || user.username}{user.username === me.username && <span className="muted text-xs ml-1.5">你</span>}</div><div className="muted text-xs mt-1">{user.username}</div></div></div></td><td><span className={`badge ${user.role === 'admin' ? 'badge-indigo' : 'badge-neutral'}`}><Shield size={12} />{user.role === 'admin' ? '管理员' : '普通成员'}</span></td><td><span className="text-sm">{flows.filter(flow => flow.members.includes(user.username)).length} 条流程</span></td><td><div className="row-actions"><Button variant="outline" size="sm" onClick={() => { setChange({ user, role: user.role === 'admin' ? 'member' : 'admin' }); setError(''); setSuccess(''); }}>{user.role === 'admin' ? '设为普通成员' : '设为管理员'}</Button></div></td></tr>)}</tbody></table></div>}
      <div className="table-footer"><span>共 {matching.length} 位用户</span><span>角色变更以服务端实时校验为准</span></div>
    </div> : <div className="panel"><div className="panel-heading"><div><h2>我的管理角色</h2><p>账号：{me.username}</p></div><span className="badge badge-neutral">普通成员</span></div><div className="p-6 muted text-sm">你的业务资格见下方流程授权。需要流程管理权限时，请联系现有管理员。</div></div>}
    <div className="panel mt-6"><div className="panel-heading"><div><h2>{admin ? '流程成员授权' : '我的流程资格'}</h2><p>{admin ? '在对应流程中配置可提交成员、审批人及执行人。' : '以下资格来自当前模板。已提交工单始终使用提交时的冻结名单。'}</p></div><Button variant="outline" size="sm" onClick={onFlows}>前往流程<ArrowRight size={14} /></Button></div>
      {!flows.length ? <Empty icon={<GitBranch size={22} />} title="暂无流程授权" description={admin ? '先创建流程，再配置参与成员。' : '联系管理员加入所需流程。'} /> : <div className="grant-grid">{flows.map(flow => <div className="grant-card" key={flow.id}><div className="flex items-center gap-2"><GitBranch size={16} className="accent" /><h3>{flow.name}</h3></div><div className="chip-list mt-3">{admin ? <><span className="chip">{flow.members.length} 位可提交成员</span><span className="chip">{new Set(flow.stages.flatMap(stage => stage.approval_steps.flatMap(step => step.approvers))).size} 位审批人</span>{flow.kind === 'change_review' && <span className="chip">{new Set(flow.stages.flatMap(stage => stage.executors)).size} 位执行人</span>}</> : <>{flow.members.includes(me.username) && <span className="badge badge-blue">可提交申请</span>}{flow.stages.some(stage => stage.approval_steps.some(step => step.approvers.includes(me.username))) && <span className="badge badge-indigo">模板审批人</span>}{flow.stages.some(stage => stage.executors.includes(me.username)) && <span className="badge badge-green">模板执行人</span>}</>}</div></div>)}</div>}
    </div>
    <Dialog open={Boolean(change)} onOpenChange={open => !open && !saving && setChange(null)} title="更改管理角色" description={`将 ${change?.user.real_name || change?.user.username || ''} 设为${change?.role === 'admin' ? '管理员' : '普通成员'}。此操作会${change?.role === 'admin' ? '授予' : '移除'}流程模板与管理角色的配置权限，业务授权保持按流程校验。`}>
      <div className="px-6 pb-4">{error && <ErrorNotice message={error} />}{change?.user.username === me.username && <div className="notice">你正在修改自己的角色。服务端会保护系统的最后一位管理员。</div>}</div><div className="dialog-footer justify-end!"><Button variant="outline" disabled={saving} onClick={() => setChange(null)}>取消</Button><Button disabled={saving} onClick={saveRole}>{saving ? '正在更新…' : '确认更改'}</Button></div>
    </Dialog>
  </>;
}
