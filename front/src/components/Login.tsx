import { ArrowLeft, ArrowRight, Database, Eye, EyeOff, Fingerprint, LockKeyhole, ShieldCheck } from 'lucide-react';
import { useEffect, useState, type FormEvent } from 'react';
import { api, errorMessage, session } from '../lib/api';
import { Button } from './ui/button';
import { ErrorNotice } from './ui/feedback';

export function Login({ onSuccess, expired }: { onSuccess: () => void; expired: boolean }) {
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [code, setCode] = useState('');
  const [ticket, setTicket] = useState('');
  const [showPassword, setShowPassword] = useState(false);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  const [oidcURL, setOidcURL] = useState('');

  useEffect(() => {
    let active = true;
    void api.oidcState().then(state => {
      if (!active || !state.enabled || !state.authUrl) return;
      try {
        const url = new URL(state.authUrl);
        if (['https:', 'http:'].includes(url.protocol)) setOidcURL(url.href);
      } catch { /* Ignore an invalid provider URL; local login stays available. */ }
    }).catch(() => {});
    return () => { active = false; };
  }, []);

  async function submit(event: FormEvent) {
    event.preventDefault(); setLoading(true); setError('');
    try {
      const result = ticket ? await api.mfa(ticket, code) : await api.login(username, password);
      if (result.mfa_required && result.ticket) { setTicket(result.ticket); setPassword(''); return; }
      if (!result.token) throw new Error('登录未返回有效凭据，请重新登录。');
      session.save(result.token); setPassword(''); setTicket(''); setCode(''); onSuccess();
    } catch (failure) { setError(errorMessage(failure)); }
    finally { setLoading(false); }
  }

  return <div className="login-page"><div className="login-brand"><span className="brand-mark"><Database size={21} /></span><span>Yearning<span className="brand-version">4.0</span></span></div><main className="login-card"><div className="login-icon">{ticket ? <Fingerprint size={26} /> : <LockKeyhole size={25} />}</div><div className="text-center"><h1>{ticket ? '验证你的身份' : '登录工作台'}</h1><p className="muted mt-2 text-sm">{ticket ? '输入认证器中的六位动态验证码' : '安全、有序地管理每一次数据库变更'}</p></div>
    <form onSubmit={submit} className="login-form">{expired && !error && <div className="notice">会话已过期，请重新登录。</div>}{error && <ErrorNotice message={error} />}{ticket ? <div className="field"><label htmlFor="login-code">动态验证码</label><input id="login-code" value={code} onChange={event => setCode(event.target.value.replace(/\D/g, '').slice(0, 6))} inputMode="numeric" autoComplete="one-time-code" pattern="[0-9]{6}" minLength={6} maxLength={6} autoFocus required placeholder="000000" className="code-input" /></div> : <><div className="field"><label htmlFor="login-username">账号</label><input id="login-username" value={username} onChange={event => setUsername(event.target.value)} autoComplete="username" required autoFocus placeholder="输入你的账号" /></div><div className="field"><label htmlFor="login-password">密码</label><div className="password-control"><input id="login-password" type={showPassword ? 'text' : 'password'} value={password} onChange={event => setPassword(event.target.value)} autoComplete="current-password" required placeholder="输入你的密码" /><button type="button" aria-label={showPassword ? '隐藏密码' : '显示密码'} onClick={() => setShowPassword(!showPassword)}>{showPassword ? <EyeOff size={16} /> : <Eye size={16} />}</button></div></div></>}
      <Button type="submit" className="w-full" disabled={loading}>{loading ? '正在验证…' : ticket ? '验证并登录' : '登录工作台'}<ArrowRight size={16} /></Button>{ticket && <Button variant="ghost" className="w-full" disabled={loading} onClick={() => { setTicket(''); setCode(''); setError(''); }}><ArrowLeft size={14} />返回账号登录</Button>}
    </form>{oidcURL && !ticket && <Button variant="outline" className="w-full mt-3" asChild><a href={oidcURL}>使用企业 SSO 登录<ArrowRight size={15} /></a></Button>}<div className="login-footer"><ShieldCheck size={14} />角色与业务权限独立校验</div></main><p className="login-caption">数据库变更治理 · Yearning Workspace</p></div>;
}
