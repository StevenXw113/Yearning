import { AlertCircle, Check, LoaderCircle, RefreshCw } from 'lucide-react';
import type { ReactNode } from 'react';
import { Button } from './button';

export function ErrorNotice({ message, retry }: { message: string; retry?: () => void }) {
  return <div className="notice notice-error" role="alert"><AlertCircle size={17} /><span className="flex-1">{message}</span>{retry && <Button variant="ghost" size="sm" onClick={retry}><RefreshCw size={14} />重试</Button>}</div>;
}
export function Loading({ label = '正在加载…' }: { label?: string }) {
  return <div className="loading-state" role="status"><LoaderCircle className="animate-spin" size={22} /><span>{label}</span></div>;
}
export function Empty({ icon, title, description, children }: { icon: ReactNode; title: string; description: string; children?: ReactNode }) {
  return <div className="empty-state"><div className="empty-icon">{icon}</div><h3>{title}</h3><p>{description}</p>{children}</div>;
}
export function SuccessNotice({ children }: { children: ReactNode }) {
  return <div className="notice notice-success" role="status"><Check size={16} />{children}</div>;
}
