import { createContext, useCallback, useContext, useEffect, useMemo, useState } from "react";
import type { ReactNode } from "react";
import * as authApi from "./auth-api";
import type { AuthUser } from "./auth-api";
import { AuthApiError } from "./auth-api";

type AuthStatus = "loading" | "authenticated" | "unauthenticated" | "unavailable";

interface AuthContextValue {
  status: AuthStatus;
  user: AuthUser | null;
  error: string | null;
  login: (input: {
    username: string;
    password: string;
    captcha_id: string;
    captcha_answer: string;
  }) => Promise<void>;
  logout: () => Promise<void>;
  retry: () => void;
}

const AuthContext = createContext<AuthContextValue | null>(null);

export function AuthProvider({ children }: { children: ReactNode }) {
  const [status, setStatus] = useState<AuthStatus>("loading");
  const [user, setUser] = useState<AuthUser | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [reloadKey, setReloadKey] = useState(0);

  useEffect(() => {
    let active = true;
    setStatus("loading");
    authApi.getCurrentSession()
      .then((currentUser) => {
        if (!active) return;
        setUser(currentUser);
        setStatus(currentUser ? "authenticated" : "unauthenticated");
        setError(null);
      })
      .catch((reason: unknown) => {
        if (!active) return;
        setUser(null);
        setStatus("unavailable");
        setError(reason instanceof Error ? reason.message : "认证服务暂时不可用。");
      });
    return () => {
      active = false;
    };
  }, [reloadKey]);

  const signIn = useCallback(async (input: {
    username: string;
    password: string;
    captcha_id: string;
    captcha_answer: string;
  }) => {
    const currentUser = await authApi.login(input);
    setUser(currentUser);
    setStatus("authenticated");
    setError(null);
  }, []);

  const signOut = useCallback(async () => {
    try {
      await authApi.logout();
    } catch (reason) {
      if (!(reason instanceof AuthApiError) || reason.status !== 401) {
        throw reason;
      }
    }
    setUser(null);
    setStatus("unauthenticated");
  }, []);

  const retry = useCallback(() => setReloadKey((value) => value + 1), []);
  const value = useMemo<AuthContextValue>(() => ({
    status, user, error, login: signIn, logout: signOut, retry,
  }), [status, user, error, signIn, signOut, retry]);

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

export function useAuth(): AuthContextValue {
  const context = useContext(AuthContext);
  if (!context) {
    throw new Error("useAuth must be used inside AuthProvider");
  }
  return context;
}
