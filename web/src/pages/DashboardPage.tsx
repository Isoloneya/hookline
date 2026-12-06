import { useQuery } from "@tanstack/react-query";

export function DashboardPage() {
  const health = useQuery({
    queryKey: ["health"],
    queryFn: async () => {
      const response = await fetch("/health/live");
      if (!response.ok) {
        throw new Error(`HTTP ${response.status}`);
      }
      return (await response.json()) as { status: string };
    },
    refetchInterval: 5000,
  });

  return (
    <main>
      <h1>Hookline</h1>
      <p>
        API:{" "}
        {health.isPending ? "перевірка" : health.isError ? "недоступний" : health.data.status}
      </p>
    </main>
  );
}
