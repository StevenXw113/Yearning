import * as Popover from '@radix-ui/react-popover';
import { Check, ChevronsUpDown, Search, X } from 'lucide-react';
import { useId, useState } from 'react';
import type { User } from '../types';
import { Button } from './ui/button';

export function UserPicker({ label, value, users, onChange, hint }: {
  label: string; value: string[]; users: User[]; onChange: (users: string[]) => void; hint?: string;
}) {
  const id = useId();
  const [query, setQuery] = useState('');
  const filtered = users.filter(user => `${user.username} ${user.real_name}`.toLowerCase().includes(query.toLowerCase()));
  function toggle(username: string) { onChange(value.includes(username) ? value.filter(item => item !== username) : [...value, username]); }
  return <div className="field">
    <label htmlFor={id}>{label}</label>
    <Popover.Root>
      <Popover.Trigger asChild><Button id={id} variant="outline" className="picker-trigger"><span>{value.length ? `已选择 ${value.length} 人` : '选择用户'}</span><ChevronsUpDown size={14} /></Button></Popover.Trigger>
      <Popover.Portal><Popover.Content className="picker-content" align="start" sideOffset={5} collisionPadding={16}>
        <div className="search-control"><Search size={15} /><input aria-label={`搜索${label}`} placeholder="搜索姓名或账号…" value={query} onChange={event => setQuery(event.target.value)} /></div>
        <div className="picker-list">
          {filtered.map(user => <label key={user.username} className="picker-option"><input type="checkbox" checked={value.includes(user.username)} onChange={() => toggle(user.username)} /><span className="avatar avatar-small">{(user.real_name || user.username).slice(0, 1)}</span><span className="flex-1"><span className="block">{user.real_name || user.username}</span><span className="muted text-xs">{user.username}</span></span>{value.includes(user.username) && <Check size={14} className="accent" />}</label>)}
          {!filtered.length && <p className="muted text-sm p-4">没有匹配的用户</p>}
        </div>
        <div className="picker-footer">{value.length} 人已选<Popover.Close asChild><Button size="sm" variant="ghost">完成</Button></Popover.Close></div>
      </Popover.Content></Popover.Portal>
    </Popover.Root>
    {value.length > 0 && <div className="chip-list">{value.map(username => <span className="chip" key={username}>{users.find(user => user.username === username)?.real_name || username}<button type="button" aria-label={`移除 ${username}`} onClick={() => toggle(username)}><X size={12} /></button></span>)}</div>}
    {hint && <p className="field-hint">{hint}</p>}
  </div>;
}
