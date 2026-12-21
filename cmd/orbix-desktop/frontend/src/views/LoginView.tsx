import React, { useState } from "react";
import { Lock, Moon, ShieldCheck, Sun } from "lucide-react";
import { Button, Card, Input, Label } from "../components/ui";
import { WebSessionInfo, loginWeb } from "../lib/orbix";

export function LoginView({
  dark,
  onToggleDark,
  onLoggedIn,
  sessionNotice,
}: {
  dark: boolean;
  onToggleDark: () => void;
  onLoggedIn: (session: WebSessionInfo) => void;
  sessionNotice?: string | null;
}) {
  const [username, setUsername] = useState("admin");
  const [password, setPassword] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!username.trim() || !password) {
      setError("Enter both username and password.");
      return;
    }
    setSubmitting(true);
    setError(null);
    try {
      const sess = await loginWeb(username.trim(), password);
      setPassword("");
      onLoggedIn(sess);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="min-h-screen flex flex-col items-center justify-center p-6 bg-slate-50 dark:bg-[#0b0f19] relative">
      <button
        type="button"
        onClick={onToggleDark}
        className="absolute top-5 right-5 p-2 rounded-lg border bg-white dark:bg-[#0f1624] hover:bg-slate-100 dark:hover:bg-slate-800 text-slate-500"
        title="Toggle Light / Dark mode"
      >
        {dark ? <Sun className="h-4 w-4" /> : <Moon className="h-4 w-4" />}
      </button>

      <div className="w-full max-w-md space-y-6">
        <div className="text-center space-y-2">
          <div className="mx-auto h-12 w-12 rounded-2xl bg-indigo-600 text-white flex items-center justify-center text-xl font-bold shadow-lg shadow-indigo-600/25">
            O
          </div>
          <h1 className="text-2xl font-semibold tracking-tight">Orbix Deploy</h1>
          <p className="text-sm text-slate-500 dark:text-slate-400">
            Sign in to manage <span className="font-mono text-xs">{window.location.host}</span>
          </p>
        </div>

        <Card className="p-6 space-y-5">
          {sessionNotice && (
            <div className="rounded-lg border border-amber-500/40 bg-amber-500/10 px-3.5 py-2.5 text-xs text-amber-700 dark:text-amber-300">
              {sessionNotice}
            </div>
          )}

          {error && (
            <div className="rounded-lg border border-rose-500/40 bg-rose-500/10 px-3.5 py-2.5 text-xs text-rose-600 dark:text-rose-300">
              {error}
            </div>
          )}

          <form onSubmit={handleSubmit} className="space-y-4">
            <div>
              <Label>Username</Label>
              <Input
                type="text"
                autoComplete="username"
                autoFocus
                value={username}
                onChange={(e) => setUsername(e.target.value)}
                placeholder="admin"
                disabled={submitting}
              />
            </div>

            <div>
              <Label>Password</Label>
              <Input
                type="password"
                autoComplete="current-password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                placeholder="••••••••••••"
                disabled={submitting}
              />
            </div>

            <Button type="submit" className="w-full justify-center" disabled={submitting}>
              <Lock className="h-4 w-4" />
              {submitting ? "Signing in..." : "Sign in"}
            </Button>
          </form>

          <div className="pt-3 border-t flex items-center gap-2 text-xs text-slate-500 dark:text-slate-400">
            <ShieldCheck className="h-4 w-4 text-emerald-500 shrink-0" />
            <span>Protected with HttpOnly session cookie, CSRF token, and login rate limiting.</span>
          </div>
        </Card>
      </div>
    </div>
  );
}
