import { ArrowDownRight, ArrowRight, Database, GitBranch, Layers3, LockKeyhole, ShieldCheck, Users } from 'lucide-react';
import type { Flow, Identity } from '../types';
import { kindLabels } from '../types';
import { Button } from '../components/ui/button';
import { Empty, Loading } from '../components/ui/feedback';

export function Workspace({ me, flows, loading, onFlows, onDetail }: {
  me: Identity; flows: Flow[]; loading: boolean; onFlows: () => void; onDetail: (flow: Flow) => void;
}) {
  const enabled = flows.filter(flow => flow.enabled);
  const own = enabled.filter(flow => flow.members.includes(me.username));
  const metrics = [
    { label: '可见流程', value: flows.length, description: me.role === 'admin' ? '管理范围内的全部流程' : '与你相关的流程', icon: GitBranch, tone: 'indigo' },
    { label: '我可提交', value: own.length, description: '已启用且显式加入的流程', icon: Users, tone: 'blue' },
    { label: '变更流程', value: enabled.filter(flow => flow.kind === 'change_review').length, description: '审批与执行相互独立', icon: Layers3, tone: 'green' },
    { label: '查询授权流程', value: enabled.filter(flow => flow.kind === 'query_access').length, description: '审批数据源访问资格', icon: Database, tone: 'amber' },
  ];
  return <>
    <div className="page-heading"><div><div className="eyebrow">YOUR WORKSPACE</div><h1>你好，{me.real_name || me.username}<span className="heading-dot">.</span></h1><p>从一条明确的流程开始，让变更有序，让授权清晰。</p></div><Button variant="outline" onClick={onFlows}>浏览流程<ArrowRight size={15} /></Button></div>
    <div className="metrics-grid">{metrics.map(metric => <div className="metric-card" key={metric.label}><div className="metric-label"><span>{metric.label}</span><span className={`metric-icon metric-${metric.tone}`}><metric.icon size={17} /></span></div><div className="metric-value">{loading ? '—' : metric.value}<span className="muted text-sm font-normal">条</span></div><p>{metric.description}</p></div>)}</div>
    <div className="workspace-grid"><div className="panel"><div className="panel-heading"><div><h2>流程概览</h2><p>当前版本的阶段、成员与运行状态</p></div><Button variant="ghost" size="sm" onClick={onFlows}>查看全部<ArrowRight size={14} /></Button></div>{loading ? <Loading /> : !flows.length ? <Empty icon={<GitBranch size={24} />} title="从你的第一条流程开始" description={me.role === 'admin' ? '建立审批路径，为成员分配提交与操作资格。' : '加入流程后，相关的业务资格会显示在这里。'}><Button variant="outline" onClick={onFlows}>{me.role === 'admin' ? '管理流程' : '查看流程'}<ArrowRight size={14} /></Button></Empty> : <div className="overview-list">{[...flows].sort((a, b) => b.id - a.id).slice(0, 5).map(flow => <button type="button" className="overview-row" key={flow.id} onClick={() => onDetail(flow)}><span className={`flow-icon ${flow.kind === 'query_access' ? 'query-icon' : ''}`}><GitBranch size={18} /></span><span className="min-w-0 flex-1 text-left"><span className="flow-name">{flow.name}</span><span className="flow-description">{kindLabels[flow.kind]} · {flow.stages.length} 阶段 · {flow.members.length} 位成员</span></span><span className={`badge ${flow.enabled ? 'badge-green' : 'badge-neutral'}`}><span className="status-dot" />{flow.enabled ? '已启用' : '已停用'}</span><ArrowRight size={15} className="muted" /></button>)}</div>}</div>
      <div className="panel governance-panel"><div className="panel-heading"><div><h2>治理原则</h2><p>从授权到执行，始终保持明确边界</p></div><ShieldCheck size={18} className="accent" /></div><div className="principle-list"><div><span>01</span><div><h3>流程是授权单元</h3><p>数据源按阶段组合，成员按流程分配，无需反复配置每个数据源的权限组。</p></div></div><div><span>02</span><div><h3>提交即冻结</h3><p>参与人和阶段链路保留提交时版本，后续模板修改不改变在途工单。</p></div></div><div><span>03</span><div><h3>审批与执行分离</h3><p>审批通过进入待执行，由冻结执行人独立发起操作。</p></div></div></div><div className="governance-footer"><LockKeyhole size={14} />管理员身份不提供业务绕过权限</div></div></div>
    <div className="workspace-callout"><div className="callout-icon"><GitBranch size={22} /></div><div><h3>把一次跨环境变更，组织成一条流程。</h3><p>按顺序编排测试、预发和生产数据源，为每个阶段设置审批人与执行人。</p></div><Button variant="outline" onClick={onFlows}>了解我的流程<ArrowDownRight size={15} /></Button></div>
  </>;
}
