import { COMMON_URI, request, type Res } from '@/config/request';

export interface TaskOperation {
  value: number;
  label: string;
  group: 'data' | 'compound' | 'key';
  engines: number[];
}
export interface TaskSource {
  source_id: string;
  source: string;
  idc: string;
  db_type: number;
}
export function operationGroups(
  ops: TaskOperation[],
  translate: (key: string) => string,
) {
  return [...new Set(ops.map((op) => op.group))].map((group) => ({
    label: translate('auto.group.' + group),
    options: ops
      .filter((op) => op.group === group)
      .map(({ value, label }) => ({ value, label })),
  }));
}

export interface AutoTask {
  id?: number;
  task_id?: string;
  name: string;
  tp?: number;
  data_base: string;
  table: string;
  affect_rows: number;
  status: number;
  idc: string;
  source: string;
  source_id: string;
}
export interface AutoTaskExpr {
  text: string;
  tp?: number;
  status?: number;
}
export interface AutoTaskParams {
  current: number;
  pageSize: number;
  expr: AutoTaskExpr;
}
export type SavedTask = Required<AutoTask>;
interface AutoTaskResp {
  operations: TaskOperation[];
  data: SavedTask[];
  page: number;
}
const endpoint = COMMON_URI + '/manage/task';
export function getTaskSources() {
  return request.get<Res<TaskSource[]>>(endpoint, { feedback: 'local' });
}
export function getAutoTaskList(params: AutoTaskParams) {
  return request.put<Res<AutoTaskResp>>(endpoint, params, {
    feedback: 'local',
  });
}
export function updateAutoTask(tp: 'curd' | 'active', task: AutoTask) {
  return request.post<Res<unknown>>(
    endpoint,
    {
      tp,
      task:
        tp === 'active'
          ? { id: task.id, task_id: task.task_id, status: task.status }
          : task,
    },
    { feedback: 'local' },
  );
}
export function deleteAutoTask(id: string) {
  return request.delete<Res<unknown>>(endpoint, {
    params: { task_id: id },
    feedback: 'local',
  });
}
