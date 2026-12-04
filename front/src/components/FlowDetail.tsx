import { ArrowRight, Check, Database, GitBranch, LockKeyhole, Pencil, ShieldCheck, Users } from 'lucide-react';
import type { Flow, Options } from '../types';
import { kindLabels } from '../types';
import { Button } from './ui/button';
import { Dialog } from './ui/dialog';

export function FlowDetail({ flow, options, canEdit, onClose, onEdit }: {
  flow: Flow; options: Options | null; canEdit: boolean; onClose: () => void; onEdit: () => void;
}) {
  const userName = (username: string) => options?.users.find(user => user.username === username)?.real_name || username;
  return <Dialog open onOpenChange={open => !open && onClose()} title={flow.name} description={flow.description || '查看流程阶段、参与人及授权范围。'} wide>
    <div className="detail-scroll">
      <div className="detail-meta"><span className={`badge ${flow.kind === 'change_review' ? 'badge-indigo' : 'badge-blue'}`}><GitBranch size={12} />{kindLabels[flow.kind]}</span><span className={`badge ${flow.enabled ? 'badge-green' : 'badge-neutral'}`}><span className="status-dot" />{flow.enabled ? '已启用' : '已停用'}</span><span className="muted text-xs">版本 v{flow.version}</span></div>
      <div className="notice"><LockKeyhole size={16} /><span>工单提交时冻结当前流程与参与人。模板修改不影响已提交工单。</span></div>
      <div className="detail-members"><div className="section-kicker"><Users size={15} />流程成员 <span className="muted">{flow.members.length}</span></div><div className="chip-list mt-3">{flow.members.length ? flow.members.map(user => <span className="chip" key={user}>{userName(user)}</span>) : <p className="muted text-sm">尚未分配成员，当前无人拥有提交资格。</p>}</div></div>
      <div className="timeline">
        {flow.stages.map((stage, stageIndex) => <div className="timeline-stage" key={stageIndex}>
          <div className="timeline-marker">{stageIndex + 1}</div>
          <div className="timeline-body"><div className="section-heading"><div><h3>{stage.name}</h3><p className="muted text-xs mt-1 flex items-center gap-1.5"><Database size={12} />{options?.sources.find(source => source.source_id === stage.source_id)?.source || stage.source_id}<span className="muted">/</span>{stage.database}</p></div><span className="badge badge-neutral">{options?.rules.find(rule => rule.id === stage.rule_id)?.name || (stage.rule_id === 0 ? '全局规则' : `规则 #${stage.rule_id}`)}</span></div>
            <div className="detail-step-list">{stage.approval_steps.map((step, stepIndex) => <div className="detail-step" key={stepIndex}><span className="detail-step-icon"><Check size={13} /></span><div><div className="text-sm font-medium">{step.name}</div><div className="muted text-xs mt-1">{step.approvers.map(userName).join('、')}</div></div><span className="muted text-xs ml-auto">审批 {stepIndex + 1}</span></div>)}
              {flow.kind === 'change_review' && <div className="detail-step execution-step"><span className="detail-step-icon"><ShieldCheck size={14} /></span><div><div className="text-sm font-medium">独立执行</div><div className="muted text-xs mt-1">{stage.executors.map(userName).join('、')}</div></div><span className="badge badge-neutral ml-auto">审批后等待执行</span></div>}
            </div>
            {stageIndex < flow.stages.length - 1 && <p className="timeline-next"><ArrowRight size={12} />执行成功后进入下一阶段</p>}
          </div>
        </div>)}
      </div>
    </div>
    <div className="dialog-footer"><span className="muted text-xs">{flow.stages.length} 个串行阶段 · {flow.stages.reduce((total, stage) => total + stage.approval_steps.length, 0)} 个审批步骤</span><div className="flex gap-2"><Button variant="outline" onClick={onClose}>关闭</Button>{canEdit && <Button onClick={onEdit}><Pencil size={14} />编辑流程</Button>}</div></div>
  </Dialog>;
}
