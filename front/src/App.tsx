import { ArrowRight, ChevronRight, Command, Database, FileJson2, GitBranch, LayoutDashboard, LoaderCircle, LogOut, Menu, Moon, RefreshCw, Search, ShieldCheck, Sun, Users, X } from 'lucide-react';
import { useCallback, useEffect, useState } from 'react';
import { Login } from './components/Login';
import { FlowDetail } from './components/FlowDetail';
import { Button } from './components/ui/button';
import { Dialog } from './components/ui/dialog';
import { ErrorNotice, Loading } from './components/ui/feedback';
import { api, errorMessage, session } from './lib/api';
import { Flows } from './pages/Flows';
import { Permissions } from './pages/Permissions';
import { Workspace } from './pages/Workspace';
import { Catalog } from './pages/Catalog';
import type { Flow, Identity, Options, User } from './types';

type Page = 'workspace' | 'flows' | 'permissions' | 'sources' | 'rules' | 'accounts';
function currentPage(): Page {
  const page = window.location.hash.replace('#/', '');
  return ['flows', 'permissions', 'sources', 'rules', 'accounts'].includes(page) ? page as Page : 'workspace';
}

const navItems = [
  { id: 'workspace' as const, title: '工作台', icon: LayoutDashboard, group: '工作空间' },
  { id: 'flows' as const, title: '流程管理', icon: GitBranch, group: '治理管理' },
  { id: 'permissions' as const, title: '权限与成员', icon: Users, group: '治理管理' },
  { id: 'sources' as const, title: '数据源管理', icon: Database, group: '资源配置' },
  { id: 'rules' as const, title: '审核规则', icon: FileJson2, group: '资源配置' },
  { id: 'accounts' as const, title: '账号管理', icon: Users, group: '资源配置' },
];

export default function App() {
  const [authenticated, setAuthenticated] = useState(() => {
    if (window.location.hash.startsWith('#token=')) {
      const token = new URLSearchParams(window.location.hash.slice(1)).get('token');
      window.history.replaceState(null, '', `${window.location.pathname}${window.location.search}#/workspace`);
      if (token) session.save(token);
    }
    return Boolean(session.token());
  });
  const [expired, setExpired] = useState(false);
  const [me, setMe] = useState<Identity | null>(null);
  const [flows, setFlows] = useState<Flow[]>([]);
  const [options, setOptions] = useState<Options | null>(null);
  const [users, setUsers] = useState<User[]>([]);
  const [loading, setLoading] = useState(true);
  const [ready, setReady] = useState(false);
  const [error, setError] = useState('');
  const [page, setPage] = useState<Page>(currentPage);
  const [menuOpen, setMenuOpen] = useState(false);
  const [commandOpen, setCommandOpen] = useState(false);
  const [commandQuery, setCommandQuery] = useState('');
  const [detail, setDetail] = useState<Flow | null>(null);
  const [dark, setDark] = useState(() => localStorage.getItem('yearning.v4.theme') !== 'light');

  useEffect(() => {
    document.documentElement.classList.toggle('dark', dark);
    localStorage.setItem('yearning.v4.theme', dark ? 'dark' : 'light');
  }, [dark]);

  useEffect(() => {
    const change = () => { setPage(currentPage()); setMenuOpen(false); };
    const expiredSession = () => { setAuthenticated(false); setMe(null); setFlows([]); setUsers([]); setOptions(null); setReady(false); setExpired(true); };
    const shortcut = (event: KeyboardEvent) => { if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'k') { event.preventDefault(); setCommandOpen(value => !value); } };
    window.addEventListener('hashchange', change); window.addEventListener('yearning:session-expired', expiredSession); window.addEventListener('keydown', shortcut);
    return () => { window.removeEventListener('hashchange', change); window.removeEventListener('yearning:session-expired', expiredSession); window.removeEventListener('keydown', shortcut); };
  }, []);

  const reload = useCallback(async () => {
    setLoading(true); setError('');
    try {
      const identity = await api.me();
      setMe(identity);
      const [nextFlows, nextOptions, nextUsers] = await Promise.all([
        api.flows(), identity.role === 'admin' ? api.options() : Promise.resolve(null), identity.role === 'admin' ? api.users() : Promise.resolve([]),
      ]);
      setFlows(nextFlows ?? []); setOptions(nextOptions); setUsers(nextUsers ?? []); setReady(true);
    } catch (failure) { setError(errorMessage(failure)); throw failure; }
    finally { setLoading(false); }
  }, []);

  useEffect(() => { if (authenticated) void reload().catch(() => {}); }, [authenticated, reload]);

  function navigate(target: Page) { window.location.hash = `/${target}`; setPage(target); setMenuOpen(false); setCommandOpen(false); setCommandQuery(''); }
  function logout() { session.clear(); setAuthenticated(false); setMe(null); setFlows([]); setOptions(null); setUsers([]); setReady(false); setExpired(false); setDetail(null); }
  const activeTitle = page === 'permissions' && me?.role !== 'admin' ? '我的授权' : navItems.find(item => item.id === page)?.title;
  const safeReload = () => { void reload().catch(() => {}); };

  if (!authenticated) return <><Login expired={expired} onSuccess={() => { setExpired(false); setAuthenticated(true); }} /><Button variant="ghost" size="icon" className="login-theme" aria-label={dark ? '切换亮色主题' : '切换暗色主题'} onClick={() => setDark(!dark)}>{dark ? <Sun size={18} /> : <Moon size={18} />}</Button></>;
  if (!me && loading) return <div className="initial-loading"><Database size={28} className="accent" /><Loading label="正在验证身份与权限…" /></div>;
  if (!me) return <div className="initial-loading"><div className="max-w-lg w-full"><ErrorNotice message={error || '暂时无法读取账号权限。'} retry={safeReload} /><Button className="mt-4" variant="outline" onClick={logout}>返回登录</Button></div></div>;

  return <div className="app-shell"><a className="skip-link" href="#main-content" onClick={event => { event.preventDefault(); document.getElementById('main-content')?.focus(); }}>跳转到主要内容</a>
    {menuOpen && <div className="sidebar-backdrop" onClick={() => setMenuOpen(false)} />}
    <aside className={`sidebar ${menuOpen ? 'sidebar-open' : ''}`} aria-label="主导航"><div className="sidebar-brand"><span className="brand-mark"><Database size={20} /></span><div><span className="brand-name">Yearning</span><span className="brand-subtitle">DATABASE GOVERNANCE</span></div><span className="brand-version">4.0</span><Button variant="ghost" size="icon" className="sidebar-close" aria-label="关闭导航" onClick={() => setMenuOpen(false)}><X size={18} /></Button></div>
      <button type="button" className="organization-switch" onClick={() => navigate('workspace')}><span className="organization-icon"><LayersIcon /></span><span><strong>数据库治理工作空间</strong><small>Yearning Workspace</small></span><ChevronRight size={14} /></button>
      <nav>{['工作空间', '治理管理', ...(me.role === 'admin' ? ['资源配置'] : [])].map(group => <div className="nav-group" key={group}><div className="nav-group-label">{group}</div>{navItems.filter(item => item.group === group).map(item => <a key={item.id} href={`#/${item.id}`} onClick={() => setMenuOpen(false)} className={`nav-link ${page === item.id ? 'active' : ''}`} aria-current={page === item.id ? 'page' : undefined}><item.icon size={18} /><span>{item.id === 'permissions' && me.role !== 'admin' ? '我的授权' : item.title}</span>{item.id === 'flows' && ready && <span className="nav-count">{flows.length}</span>}</a>)}</div>)}</nav>
      <div className="sidebar-bottom"><div className="sidebar-note"><ShieldCheck size={17} /><div><strong>权限边界清晰可见</strong><p>管理角色与业务授权独立</p></div></div><div className="sidebar-user"><span className="avatar">{(me.real_name || me.username).slice(0, 1)}</span><span><strong>{me.real_name || me.username}</strong><small>{me.role === 'admin' ? '管理员' : '普通成员'} · {me.username}</small></span><Button variant="ghost" size="icon" aria-label="退出登录" onClick={logout}><LogOut size={16} /></Button></div></div>
    </aside>
    <div className="main-shell"><header className="topbar"><div className="flex items-center gap-3"><Button variant="ghost" size="icon" className="mobile-menu" aria-label="打开导航" aria-expanded={menuOpen} onClick={() => setMenuOpen(!menuOpen)}><Menu size={19} /></Button><div className="breadcrumb"><span>工作空间</span><ChevronRight size={13} /><strong>{activeTitle}</strong></div></div><div className="topbar-actions"><Button variant="outline" className="command-trigger" onClick={() => { setCommandQuery(''); setCommandOpen(true); }}><Search size={14} /><span>搜索与导航</span><kbd><Command size={10} />K</kbd></Button><Button variant="ghost" size="icon" aria-label="刷新工作台数据" onClick={safeReload} disabled={loading}>{loading ? <LoaderCircle size={17} className="animate-spin" /> : <RefreshCw size={17} />}</Button><Button variant="ghost" size="icon" aria-label={dark ? '切换亮色主题' : '切换暗色主题'} onClick={() => setDark(!dark)}>{dark ? <Sun size={18} /> : <Moon size={18} />}</Button><span className="topbar-divider" /><span className="avatar avatar-small topbar-avatar">{(me.real_name || me.username).slice(0, 1)}</span></div></header>
      <main id="main-content" tabIndex={-1} className="main-content">{error && <ErrorNotice message={error} retry={safeReload} />}{ready ? <>{page === 'workspace' && <Workspace me={me} flows={flows} loading={loading} onFlows={() => navigate('flows')} onDetail={setDetail} />}{page === 'flows' && <Flows flows={flows} options={options} admin={me.role === 'admin'} loading={loading} reload={reload} />}{page === 'permissions' && <Permissions me={me} flows={flows} users={users} loading={loading} reload={reload} onFlows={() => navigate('flows')} />}{(['sources', 'rules', 'accounts'] as const).map(section => page === section && (me.role === 'admin' ? <Catalog key={section} section={section} onChanged={reload} /> : <ErrorNotice key={section} message='当前账号没有资源管理权限。' />))}</> : !error && <Loading />}</main>
      <footer className="app-footer"><span>Yearning 4.0 <span className="footer-dot">·</span> 数据库变更治理</span><span>流程与权限工作台</span></footer>
    </div>
    <Dialog open={commandOpen} onOpenChange={setCommandOpen} title="搜索与导航" description="搜索页面或流程。使用 Tab 选择结果，Enter 打开。"><div className="command-search"><Search size={17} /><input autoFocus placeholder="搜索页面、流程名称…" value={commandQuery} onChange={event => setCommandQuery(event.target.value)} aria-label="搜索页面与流程" /></div><div className="command-results"><p className="command-group">页面</p>{navItems.filter(item => me.role === 'admin' || item.group !== '资源配置').filter(item => (item.id === 'permissions' && me.role !== 'admin' ? '我的授权' : item.title).includes(commandQuery)).map(item => <button type="button" className="command-option" onClick={() => navigate(item.id)} key={item.id}><item.icon size={16} /><span>{item.id === 'permissions' && me.role !== 'admin' ? '我的授权' : item.title}</span><ArrowRight size={14} /></button>)}{commandQuery && <><p className="command-group">流程</p>{flows.filter(flow => flow.name.toLowerCase().includes(commandQuery.toLowerCase())).slice(0, 8).map(flow => <button type="button" className="command-option" onClick={() => { setDetail(flow); setCommandOpen(false); }} key={flow.id}><GitBranch size={16} /><span>{flow.name}</span><span className="muted text-xs">v{flow.version}</span></button>)}</>}</div></Dialog>
    {detail && <FlowDetail flow={detail} options={options} canEdit={false} onClose={() => setDetail(null)} onEdit={() => { setDetail(null); navigate('flows'); }} />}
  </div>;
}

function LayersIcon() { return <Database size={17} />; }
