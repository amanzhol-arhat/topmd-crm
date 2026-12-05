import { Activity, Database, RefreshCw, Server } from "lucide-react";
import { useCallback, useEffect, useState } from "react";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";

interface DependencyStatus {
  status: string;
  error?: string;
}

interface HealthReport {
  status: string;
  source: string;
  timestamp: string;
  dependencies: Record<string, DependencyStatus>;
}

const NAV_ITEMS = [
  "Заявки",
  "Диалоги",
  "Контакты",
  "Проекты",
  "Задачи",
  "Аналитика",
];

export function App() {
  const [health, setHealth] = useState<HealthReport | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);

  const loadHealth = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const res = await fetch("/healthz");
      const data = (await res.json()) as HealthReport;
      setHealth(data);
    } catch {
      setError("Backend недоступен (ожидается http://localhost:8080/healthz)");
      setHealth(null);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadHealth();
  }, [loadHealth]);

  const pgStatus = health?.dependencies?.postgres?.status ?? "unknown";
  const vkStatus = health?.dependencies?.valkey?.status ?? "unknown";

  return (
    <div className="flex min-h-screen bg-[#EEF2F6] text-[#1B2733]">
      <aside className="flex w-56 flex-col bg-[#0E2A3E] text-[#C9D6E2]">
        <div className="border-b border-white/10 px-4 py-4">
          <div className="text-base font-semibold text-white">TopMD CRM</div>
          <div className="text-xs text-[#C9D6E2]/80">Foundation v1</div>
        </div>
        <nav className="flex-1 space-y-1 p-2">
          {NAV_ITEMS.map((label, idx) => (
            <div
              key={label}
              className={
                idx === 0
                  ? "rounded-md bg-[#1B4361] px-3 py-2 text-sm font-medium text-white"
                  : "rounded-md px-3 py-2 text-sm text-[#C9D6E2]/80"
              }
            >
              {label}
            </div>
          ))}
        </nav>
      </aside>

      <div className="flex flex-1 flex-col">
        <header className="flex items-center justify-between border-b border-[#DCE3EA] bg-white px-6 py-3">
          <div className="flex items-center gap-3">
            <h1 className="text-lg font-semibold text-[#1B2733]">
              Статус окружения
            </h1>
            {health?.source === "fixtures" && (
              <Badge variant="warning">Демо-данные</Badge>
            )}
          </div>
          <Button
            variant="outline"
            size="sm"
            onClick={() => void loadHealth()}
            disabled={loading}
          >
            <RefreshCw className="h-3.5 w-3.5" />
            Обновить
          </Button>
        </header>

        <main className="p-6">
          <Card className="max-w-xl">
            <CardHeader>
              <CardTitle className="flex items-center gap-2">
                <Activity className="h-4 w-4 text-[#1769C2]" />
                Healthcheck (`GET /healthz`)
              </CardTitle>
            </CardHeader>
            <CardContent className="space-y-3">
              {error ? (
                <div className="rounded-md bg-[#FDE8E8] p-3 text-sm text-[#B42323]">
                  {error}
                </div>
              ) : (
                <>
                  <div className="flex items-center justify-between border-b border-[#E6EBF0] pb-2">
                    <span className="flex items-center gap-2 text-sm text-[#33414E]">
                      <Server className="h-4 w-4 text-[#5A6876]" />
                      API статус
                    </span>
                    <Badge
                      variant={health?.status === "ok" ? "success" : "danger"}
                    >
                      {loading ? "Проверка..." : (health?.status ?? "—")}
                    </Badge>
                  </div>

                  <div className="flex items-center justify-between border-b border-[#E6EBF0] pb-2">
                    <span className="flex items-center gap-2 text-sm text-[#33414E]">
                      <Database className="h-4 w-4 text-[#5A6876]" />
                      PostgreSQL 16
                    </span>
                    <Badge variant={pgStatus === "ok" ? "success" : "danger"}>
                      {loading ? "..." : pgStatus}
                    </Badge>
                  </div>

                  <div className="flex items-center justify-between">
                    <span className="flex items-center gap-2 text-sm text-[#33414E]">
                      <Database className="h-4 w-4 text-[#5A6876]" />
                      Valkey 8
                    </span>
                    <Badge variant={vkStatus === "ok" ? "success" : "danger"}>
                      {loading ? "..." : vkStatus}
                    </Badge>
                  </div>
                </>
              )}
            </CardContent>
          </Card>
        </main>
      </div>
    </div>
  );
}

export default App;
