import { Archive, ArrowRight, GitBranch, Layers3, Pencil, Plus, Search, SlidersHorizontal, Users } from 'lucide-react';
import { useState } from 'react';
import { api, errorMessage } from '../lib/api';
import type { Flow, FlowKind, Options } from '../types';
import { kindLabels } from '../types';
import { emptyFlow, FlowEditor } from '../components/FlowEditor';
import { FlowDetail } from '../components/FlowDetail';
import { Button } from '../components/ui/button';
import { Dialog } from '../components/ui/dialog';
import { Empty, ErrorNotice, Loading, SuccessNotice } from '../components/ui/feedback';

export function Flows({ flows, options, admin, loading, reload }: { flows: Flow[]; options: Options | null; admin: boolean; loading: boolean; reload: () => Promise<void> }) {
  const [kind, setKind] = useState<FlowKind>('change_review');
  const [query, setQuery] = useState('');
  const [status, setStatus] = useState('all');
  const [editing, setEditing] = useState<Flow | null>(null);
  const [viewing, setViewing] = useState<Flow | null>(null);
  const [archiving, setArchiving] = useState<Flow | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [success, setSuccess] = useState('');
  const matching = flows.filter(flow => flow.kind === kind && `${flow.name} ${flow.description}`.toLowerCase().includes(query.toLowerCase()) && (status === 'all' || flow.enabled === (status === 'enabled')));

  async function saved() { await reload(); setSuccess('流程已保存，新的提交将使用当前版本。'); }
  async function archive() {
    if (!archiving) return;
    setBusy(true); setError('');
    try { await api.archiveFlow(archiving); await reload(); setArchiving(null); setSuccess('流程已归档。已冻结的工单不受影响。'); }
    catch (failure) { setError(errorMessage(failure)); }
    finally { setBusy(false); }
  }

  return <>
    <div className="page-heading"><div><div className="eyebrow">GOVERNANCE / FLOWS</div><h1>流程管理</h1><p>以流程组织权限，让每一次数据库操作遵循清晰的审批路径。</p></div>{admin && <Button onClick={() => { setError(''); setSuccess(''); setEditing(emptyFlow(kind)); }} disabled={!options}><Plus size={16} />创建流程</Button>}</div>
    {error && !archiving && <ErrorNotice message={error} />}
    {success && <SuccessNotice>{success}</SuccessNotice>}
    <div className="panel">
      <div className="flow-tabs" role="tablist" aria-label="流程类型">{(['change_review', 'query_access'] as const).map(item => <button key={item} type="button" role="tab" aria-selected={kind === item} className={kind === item ? 'flow-tab active' : 'flow-tab'} onClick={() => setKind(item)}><GitBranch size={15} />{kindLabels[item]}<span>{flows.filter(flow => flow.kind === item).length}</span></button>)}</div>
      <div className="table-toolbar"><div className="search-control"><Search size={16} /><input aria-label="搜索流程" placeholder="搜索流程名称或说明…" value={query} onChange={event => setQuery(event.target.value)} /></div><div className="filter-control"><SlidersHorizontal size={14} /><select aria-label="按状态筛选" value={status} onChange={event => setStatus(event.target.value)}><option value="all">全部状态</option><option value="enabled">已启用</option><option value="disabled">已停用</option></select></div></div>
      {loading ? <Loading /> : !matching.length ? <Empty icon={<GitBranch size={25} />} title={query || status !== 'all' ? '没有匹配的流程' : `暂无${kindLabels[kind]}流程`} description={query || status !== 'all' ? '尝试调整搜索条件或状态筛选。' : admin ? '从创建流程开始，配置成员、数据源阶段与审批步骤。' : '你加入的流程会显示在这里。请联系管理员分配流程成员资格。'}>{admin && !query && <Button variant="outline" disabled={!options} onClick={() => setEditing(emptyFlow(kind))}><Plus size={15} />创建第一个流程</Button>}</Empty> : <div className="table-scroll"><table className="data-table flow-table"><thead><tr><th>流程名称</th><th>阶段与审批</th><th>流程成员</th><th>状态</th><th>版本</th><th className="text-right!">操作</th></tr></thead><tbody>{matching.map(flow => <tr key={flow.id}>
        <td><button type="button" className="flow-name-button" onClick={() => setViewing(flow)}><span className={`flow-icon ${flow.kind === 'query_access' ? 'query-icon' : ''}`}><GitBranch size={18} /></span><span><span className="flow-name">{flow.name}</span><span className="flow-description">{flow.description || `ID ${flow.id} · ${flow.kind}`}</span></span></button></td>
        <td><div className="table-primary"><Layers3 size={14} />{flow.stages.length} 个阶段</div><div className="muted text-xs mt-1">{flow.stages.reduce((count, stage) => count + stage.approval_steps.length, 0)} 步审批{flow.kind === 'change_review' ? ' · 独立执行' : ''}</div></td>
        <td><div className="table-primary"><Users size={14} />{flow.members.length} 人</div></td>
        <td><span className={`badge ${flow.enabled ? 'badge-green' : 'badge-neutral'}`}><span className="status-dot" />{flow.enabled ? '已启用' : '已停用'}</span></td>
        <td><span className="version-label">v{flow.version}</span></td>
        <td><div className="row-actions">{admin ? <><Button variant="ghost" size="icon" aria-label={`编辑 ${flow.name}`} onClick={() => setEditing(flow)} disabled={!options}><Pencil size={15} /></Button><Button variant="ghost" size="icon" aria-label={`归档 ${flow.name}`} onClick={() => { setArchiving(flow); setError(''); }}><Archive size={15} /></Button></> : <Button variant="ghost" size="icon" aria-label={`查看 ${flow.name}`} onClick={() => setViewing(flow)}><ArrowRight size={16} /></Button>}</div></td>
      </tr>)}</tbody></table></div>}
      <div className="table-footer"><span>共 {matching.length} 条{kindLabels[kind]}流程</span><span className="hidden sm:inline">{admin ? '管理角色与业务授权独立' : '仅显示与你相关的流程'}</span></div>
    </div>
    <div className="info-grid"><div className="info-card"><span className="info-card-icon"><Layers3 size={17} /></span><div><h3>跨数据源，按阶段推进</h3><p>变更流程可串联多个环境。每阶段配置 1–10 步审批与独立执行人。</p></div></div><div className="info-card"><span className="info-card-icon"><Users size={17} /></span><div><h3>权限随流程明确分配</h3><p>成员可提交，审批人可审批，执行人负责执行。管理角色不替代业务资格。</p></div></div></div>
    {editing && options && <FlowEditor key={`${editing.id}-${editing.version}`} initial={editing} options={options} onClose={() => setEditing(null)} onSaved={saved} />}
    {viewing && <FlowDetail flow={viewing} options={options} canEdit={admin && Boolean(options)} onClose={() => setViewing(null)} onEdit={() => { setEditing(viewing); setViewing(null); }} />}
    <Dialog open={Boolean(archiving)} onOpenChange={open => !open && !busy && setArchiving(null)} title="归档流程" description={`确认归档「${archiving?.name ?? ''}」？归档后不再接受新提交，已冻结的工单保留原有审批路径。`}>
      <div className="px-6 pb-4">{error && <ErrorNotice message={error} />}</div><div className="dialog-footer justify-end!"><Button variant="outline" disabled={busy} onClick={() => setArchiving(null)}>取消</Button><Button variant="destructive" disabled={busy} onClick={archive}>{busy ? '正在归档…' : '确认归档'}</Button></div>
    </Dialog>
  </>;
}
