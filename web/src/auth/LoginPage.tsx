import { useCallback, useEffect, useState } from "react";
import type { FormEvent } from "react";
import { AuthApiError, getCaptcha } from "./auth-api";
import type { CaptchaChallenge } from "./auth-api";
import "./auth.css";

interface LoginPageProps {
  onLogin: (input: {
    username: string;
    password: string;
    captcha_id: string;
    captcha_answer: string;
  }) => Promise<void>;
}

export function LoginPage({ onLogin }: LoginPageProps) {
  const [theme] = useState<"dark" | "light">(() => {
    // The document theme is the live source of truth while authenticated.
    // localStorage is the fallback for a fresh unauthenticated page load.
    if (document.documentElement.dataset.theme === "dark") return "dark";
    if (document.documentElement.dataset.theme === "light") return "light";
    try {
      return window.localStorage.getItem("guiche-theme") === "dark" ? "dark" : "light";
    } catch {
      return "light";
    }
  });
  useEffect(() => {
    // Keep the document canvas and native controls on the same theme as the
    // authenticated workspace, including the unauthenticated login route.
    document.documentElement.dataset.theme = theme;
    document.documentElement.style.colorScheme = theme;
  }, [theme]);

  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [captchaAnswer, setCaptchaAnswer] = useState("");
  const [captcha, setCaptcha] = useState<CaptchaChallenge | null>(null);
  const [loadingCaptcha, setLoadingCaptcha] = useState(true);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const refreshCaptcha = useCallback(async () => {
    setLoadingCaptcha(true);
    setCaptchaAnswer("");
    try {
      const challenge = await getCaptcha();
      setCaptcha(challenge);
      setError(null);
    } catch (reason) {
      setCaptcha(null);
      setError(reason instanceof Error ? reason.message : "无法获取图形验证码。");
    } finally {
      setLoadingCaptcha(false);
    }
  }, []);

  useEffect(() => {
    void refreshCaptcha();
  }, [refreshCaptcha]);

  const submit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!captcha || submitting || loadingCaptcha) return;
    setSubmitting(true);
    setError(null);
    try {
      await onLogin({
        username: username.trim(),
        password,
        captcha_id: captcha.captcha_id,
        captcha_answer: captchaAnswer.trim().toUpperCase(),
      });
    } catch (reason) {
      const message = reason instanceof AuthApiError
        ? reason.message
        : reason instanceof Error ? reason.message : "登录失败，请重试。";
      setError(message);
      await refreshCaptcha();
      setError(message);
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <main className={`login-shell theme-${theme}`}>
      <section className="login-card" aria-labelledby="login-title">
        <div className="login-brand">
          <div className="login-brand-mark">鬼</div>
          <div>
            <div className="login-brand-name">鬼車</div>
            <div className="login-brand-subtitle">GUICHE SECURITY AI</div>
          </div>
        </div>

        <div className="login-heading">
          <span className="login-eyebrow">SECURE ACCESS</span>
          <h1 id="login-title">登录鬼車</h1>
          <p>使用平台账号进入 AI 安全指挥中心。</p>
        </div>

        <form className="login-form" onSubmit={(event) => void submit(event)}>
          <label htmlFor="login-username">用户名</label>
          <input
            id="login-username"
            autoComplete="username"
            value={username}
            onChange={(event) => setUsername(event.target.value)}
            placeholder="输入管理员用户名"
            maxLength={128}
            required
          />

          <div className="login-label-row">
            <label htmlFor="login-password">密码</label>
            <span>至少 8 位</span>
          </div>
          <input
            id="login-password"
            type="password"
            autoComplete="current-password"
            value={password}
            onChange={(event) => setPassword(event.target.value)}
            placeholder="输入账户密码"
            minLength={8}
            maxLength={1024}
            required
          />

          <div className="login-label-row">
            <label htmlFor="login-captcha">图形验证码</label>
            <button className="captcha-refresh" type="button" onClick={() => void refreshCaptcha()} disabled={loadingCaptcha || submitting}>
              刷新验证码
            </button>
          </div>
          <div className="captcha-row">
            <div className="captcha-image">
              {captcha && !loadingCaptcha
                ? <img src={captcha.image_url} alt="图形验证码" />
                : <span>{loadingCaptcha ? "正在获取验证码…" : "验证码加载失败"}</span>}
            </div>
            <input
              id="login-captcha"
              className="captcha-input"
              autoComplete="off"
              value={captchaAnswer}
              onChange={(event) => setCaptchaAnswer(event.target.value.toUpperCase().replace(/[^ABCDEFGHJKLMNPQRSTUVWXYZ23456789]/g, "").slice(0, 5))}
              placeholder="输入图中字符"
              maxLength={5}
              required
            />
          </div>

          {error && <div className="login-error" role="alert">{error}</div>}

          <button className="login-submit" type="submit" disabled={!captcha || loadingCaptcha || submitting || username.trim() === "" || password.length < 8 || captchaAnswer.trim().length !== 5}>
            {submitting ? "正在验证…" : "登录"}
            <span aria-hidden="true">→</span>
          </button>
        </form>

        <div className="login-security-note">
          <span className="login-security-dot" />
          <span>服务端 Session · 图形验证码 · 失败尝试限速</span>
        </div>
      </section>
      <div className="login-footer">鬼車 · AI 主导决策 · 安全策略由 Go Runtime 强制执行</div>
    </main>
  );
}
