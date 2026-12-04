import { ArrowDown, ArrowUp, Database, GitBranch, Layers3, Plus, Save, ShieldCheck, Trash2, Users } from 'lucide-react';
import { useState, type FormEvent } from 'react';
import { api, errorMessage } from '../lib/api';
import type { Flow, FlowKind, Options, Stage } from '../types';
import { kindLabels, sourceTypeLabels } from '../types';
import { UserPicker } from './UserPicker';
import { Button } from './ui/button';
import { Dialog } from './ui/dialog';
import { ErrorNotice } from './ui/feedback';

function newStage(index = 0): Stage {
  return { name: `阶段 ${index + 1}`, source_id: '', database: '', rule_id: 0, approval_steps: [{ name: '审批 1', approvers: [] }], executors: [] };
}

export function emptyFlow(kind: FlowKind = 'change_review'): Flow {
  return { id: 0, version: 0, name: '', description: '', kind, enabled: true, members: [], stages: [newStage()] };
}

export function FlowEditor({ initial, options, onClose, onSaved }: {
  initial: Flow; options: Options; onClose: () => void; onSaved: () => Promise<void>;
}) {
  const [flow, setFlow] = useState<Flow>(() => structuredClone(initial));
  const [activeStage, setActiveStage] = useState(0);
  const [error, setError] = useState('');
  const [saving, setSaving] = useState(false);
  const stage = flow.stages[activeStage];
  const isChange = flow.kind === 'change_review';
  const sources = options.sources.filter(source => isChange ? [0, 2].includes(source.is_query) : [1, 2].includes(source.is_query));

  function updateStage(patch: Partial<Stage>) {
    setFlow(current => ({ ...current, stages: current.stages.map((item, index) => index === activeStage ? { ...item, ...patch } : item) }));
  }
  function moveStage(direction: number) {
    const next = activeStage + direction;
    if (next < 0 || next >= flow.stages.length) return;
    const stages = [...flow.stages];
    [stages[activeStage], stages[next]] = [stages[next], stages[activeStage]];
    setFlow({ ...flow, stages }); setActiveStage(next);
  }
  function removeStage() {
    setFlow({ ...flow, stages: flow.stages.filter((_, index) => index !== activeStage) });
    setActiveStage(Math.max(0, activeStage - 1));
  }
  function changeKind(kind: FlowKind) {
    if (kind === flow.kind) return;
    if (flow.stages.length > 1) {
      setError('此流程包含多个阶段。请先移除多余阶段，再切换为查询授权流程。');
      return;
    }
    setFlow({ ...flow, kind, stages: flow.stages.map(item => ({ ...item, source_id: '', executors: [] })) });
    setError('');
  }
  function validate() {
    if (!flow.name.trim()) return '请填写流程名称。';
    for (const [index, item] of flow.stages.entries()) {
      const prefix = `阶段 ${index + 1}`;
      if (!item.name.trim()) return `${prefix}：请填写阶段名称。`;
      if (!item.source_id) return `${prefix}：请选择数据源。`;
      if (!item.database.trim()) return `${prefix}：请填写目标数据库。`;
      if (!item.approval_steps.length || item.approval_steps.length > 10) return `${prefix}：需要 1–10 个审批步骤。`;
      for (const [stepIndex, step] of item.approval_steps.entries()) {
        if (!step.name.trim() || !step.approvers.length) return `${prefix} / 审批 ${stepIndex + 1}：请填写步骤名称并选择审批人。`;
      }
      if (isChange && !item.executors.length) return `${prefix}：请选择独立执行人。`;
    }
    return '';
  }
  async function save(event: FormEvent) {
    event.preventDefault();
    const problem = validate();
    if (problem) { setError(problem); return; }
    setSaving(true); setError('');
    try {
      await api.saveFlow({ ...flow, name: flow.name.trim(), description: flow.description.trim(), stages: flow.stages.map(item => ({ ...item, name: item.name.trim(), database: item.database.trim() })) });
      await onSaved(); onClose();
    } catch (failure) { setError(errorMessage(failure)); }
    finally { setSaving(false); }
  }

  return <Dialog open onOpenChange={open => !open && !saving && onClose()} title={flow.id ? '编辑流程' : '创建流程'} description="定义参与人、阶段和审批路径。保存后生效，已冻结的工单保持原有快照。" wide>
    <form onSubmit={save} className="editor-form">
      <div className="editor-scroll">
        {error && <ErrorNotice message={error} />}
        <div className="editor-section">
          <div className="section-kicker"><GitBranch size={15} />基本信息</div>
          <div className="form-grid">
            <div className="field"><label htmlFor="flow-name">流程名称 <span className="required">*</span></label><input id="flow-name" value={flow.name} maxLength={100} placeholder="例如：业务库生产变更" onChange={event => setFlow({ ...flow, name: event.target.value })} autoFocus required /></div>
            <div className="field"><label htmlFor="flow-kind">流程类型</label><select id="flow-kind" value={flow.kind} disabled={Boolean(flow.id)} onChange={event => changeKind(event.target.value as FlowKind)}><option value="change_review">变更审批 · change_review</option><option value="query_access">查询授权 · query_access</option></select></div>
          </div>
          <div className="field"><label htmlFor="flow-description">说明</label><textarea id="flow-description" value={flow.description} maxLength={2000} rows={2} placeholder="描述这条流程适用的团队、环境与使用场景" onChange={event => setFlow({ ...flow, description: event.target.value })} /></div>
          <label className="check-line"><input type="checkbox" checked={flow.enabled} onChange={event => setFlow({ ...flow, enabled: event.target.checked })} /><span>启用流程</span><span className="muted text-xs">停用后不再受理新的提交</span></label>
        </div>
        <div className="editor-section">
          <div className="section-kicker"><Users size={15} />流程成员</div>
          <UserPicker label={isChange ? '可提交变更的成员' : '可申请查询授权的成员'} value={flow.members} users={options.users} onChange={members => setFlow({ ...flow, members })} hint="成员资格只授予提交权限。审批人、执行人需在阶段中分别指定，管理员也需显式加入。" />
        </div>
        <div className="editor-section pb-0!">
          <div className="section-heading"><div><div className="section-kicker"><Layers3 size={15} />阶段编排</div><p className="muted text-xs mt-1">{isChange ? '阶段依次进行，每阶段审批完成后等待执行人操作。' : '查询流程通过审批获得访问资格，查询执行独立于审批。'}</p></div>{isChange && <Button variant="outline" size="sm" onClick={() => { setFlow({ ...flow, stages: [...flow.stages, newStage(flow.stages.length)] }); setActiveStage(flow.stages.length); }}><Plus size={14} />添加阶段</Button>}</div>
          <div className="stage-tabs" role="tablist" aria-label="选择要编辑的阶段">
            {flow.stages.map((item, index) => <button type="button" role="tab" aria-selected={activeStage === index} aria-controls="stage-editor" key={index} className={activeStage === index ? 'stage-tab active' : 'stage-tab'} onClick={() => setActiveStage(index)}><span className="step-number">{index + 1}</span>{item.name || `阶段 ${index + 1}`}</button>)}
          </div>
          <div className="stage-editor" id="stage-editor" role="tabpanel" aria-label={`编辑阶段 ${activeStage + 1}`}>
            <div className="section-heading"><div className="stage-label"><Database size={16} /><span>阶段 {activeStage + 1}</span></div>{isChange && <div className="flex gap-1"><Button variant="ghost" size="icon" aria-label="阶段前移" onClick={() => moveStage(-1)} disabled={activeStage === 0}><ArrowUp size={15} /></Button><Button variant="ghost" size="icon" aria-label="阶段后移" onClick={() => moveStage(1)} disabled={activeStage === flow.stages.length - 1}><ArrowDown size={15} /></Button><Button variant="ghost" size="icon" aria-label="删除当前阶段" disabled={flow.stages.length === 1} onClick={removeStage}><Trash2 size={15} /></Button></div>}</div>
            <div className="form-grid">
              <div className="field"><label htmlFor="stage-name">阶段名称 <span className="required">*</span></label><input id="stage-name" value={stage.name} maxLength={100} onChange={event => updateStage({ name: event.target.value })} required /></div>
              <div className="field"><label htmlFor="stage-source">数据源 <span className="required">*</span></label><select id="stage-source" value={stage.source_id} onChange={event => updateStage({ source_id: event.target.value })} required><option value="">选择{isChange ? '可写' : '可查询'}数据源</option>{sources.map(source => <option key={source.source_id} value={source.source_id}>{source.source} · {sourceTypeLabels[source.db_type] ?? '其他'}</option>)}</select>{!sources.length && <p className="field-hint">暂无可用数据源，请先在数据源管理中添加连接。</p>}</div>
              <div className="field"><label htmlFor="stage-database">目标数据库 <span className="required">*</span></label><input id="stage-database" value={stage.database} maxLength={200} placeholder="数据库 / PostgreSQL schema / Redis DB" onChange={event => updateStage({ database: event.target.value })} required /></div>
              <div className="field"><label htmlFor="stage-rule">审核规则</label><select id="stage-rule" value={stage.rule_id} onChange={event => updateStage({ rule_id: Number(event.target.value) })}>{options.rules.map(rule => <option key={rule.id} value={rule.id}>{rule.name}{rule.dialect ? ` · ${rule.dialect}` : ''}</option>)}</select></div>
            </div>
            <div className="approval-heading"><span>串行审批 <span className="muted font-normal">{stage.approval_steps.length} / 10</span></span><span className="muted text-xs">同级任一通过 · 任一拒绝终止</span></div>
            <div className="approval-list">
              {stage.approval_steps.map((step, index) => <div className="approval-card" key={index}>
                <div className="approval-index">{String(index + 1).padStart(2, '0')}</div>
                <div className="approval-fields"><div className="field"><label htmlFor={`approval-name-${index}`} className="sr-only">审批步骤 {index + 1} 名称</label><input id={`approval-name-${index}`} value={step.name} maxLength={100} aria-label={`审批步骤 ${index + 1} 名称`} onChange={event => updateStage({ approval_steps: stage.approval_steps.map((item, itemIndex) => itemIndex === index ? { ...item, name: event.target.value } : item) })} required /></div><UserPicker label={`步骤 ${index + 1} 审批人`} value={step.approvers} users={options.users} onChange={approvers => updateStage({ approval_steps: stage.approval_steps.map((item, itemIndex) => itemIndex === index ? { ...item, approvers } : item) })} /></div>
                <div className="approval-actions"><Button variant="ghost" size="icon" aria-label={`审批步骤 ${index + 1} 上移`} disabled={index === 0} onClick={() => { const steps = [...stage.approval_steps]; [steps[index], steps[index - 1]] = [steps[index - 1], steps[index]]; updateStage({ approval_steps: steps }); }}><ArrowUp size={14} /></Button><Button variant="ghost" size="icon" aria-label={`删除审批步骤 ${index + 1}`} disabled={stage.approval_steps.length === 1} onClick={() => updateStage({ approval_steps: stage.approval_steps.filter((_, itemIndex) => itemIndex !== index) })}><Trash2 size={14} /></Button></div>
              </div>)}
            </div>
            <Button variant="outline" size="sm" className="w-full border-dashed!" disabled={stage.approval_steps.length >= 10} onClick={() => updateStage({ approval_steps: [...stage.approval_steps, { name: `审批 ${stage.approval_steps.length + 1}`, approvers: [] }] })}><Plus size={14} />添加审批步骤</Button>
            {isChange && <div className="execution-card"><div className="section-kicker"><ShieldCheck size={15} />独立执行步骤</div><UserPicker label="执行人" value={stage.executors} users={options.users} onChange={executors => updateStage({ executors })} hint="末级审批通过后进入待执行。只有冻结执行人可以发起该阶段执行。" /></div>}
          </div>
        </div>
      </div>
      <div className="dialog-footer"><span className="muted text-xs hidden sm:block">{kindLabels[flow.kind]} · {flow.stages.length} 个阶段{flow.id ? ` · 基于 v${flow.version}` : ''}</span><div className="flex gap-2"><Button variant="outline" disabled={saving} onClick={onClose}>取消</Button><Button type="submit" disabled={saving}><Save size={15} />{saving ? '正在保存…' : '保存流程'}</Button></div></div>
    </form>
  </Dialog>;
}
