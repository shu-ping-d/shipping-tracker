import { useQuery } from "@tanstack/react-query";
import { apiFetch, formatMoney } from "../api/client";
import type { Shipment, Summary } from "../api/types";
import ShipmentCard from "../components/ShipmentCard";

export default function DashboardPage({
  workspaceId,
  onNew,
}: {
  workspaceId: string;
  onNew: () => void;
}) {
  const summary = useQuery({
    queryKey: ["summary", workspaceId],
    queryFn: () => apiFetch<Summary>(`/api/workspaces/${workspaceId}/summary`),
  });
  const shipments = useQuery({
    queryKey: ["shipments", workspaceId],
    queryFn: async () => {
      const res = await apiFetch<{ shipments: Shipment[] }>(
        `/api/workspaces/${workspaceId}/shipments`,
      );
      return res.shipments;
    },
  });

  if (summary.isLoading || shipments.isLoading)
    return <p className="p-6">載入中…</p>;
  if (summary.isError || shipments.isError)
    return (
      <div className="p-6">
        <p className="text-red-600">載入失敗</p>
        <button
          onClick={() => {
            summary.refetch();
            shipments.refetch();
          }}
          className="mt-2 h-11 rounded-xl border px-4"
        >
          重試
        </button>
      </div>
    );

  return (
    <div className="mx-auto max-w-md space-y-4 bg-gray-50 p-4 min-h-screen">
      <div className="rounded-2xl bg-emerald-600 p-5 text-white">
        <p className="text-sm opacity-80">未結算總額</p>
        <p className="text-3xl font-bold">
          {formatMoney(summary.data!.unsettledTotalCents)}
        </p>
        <div className="mt-3 flex gap-4 text-sm">
          <span>待寄出 {summary.data!.pendingCount}</span>
          <span>待回傳 {summary.data!.shippedCount}</span>
          <span>今日完成 {summary.data!.todayDoneCount}</span>
        </div>
      </div>
      <button
        onClick={onNew}
        className="h-12 w-full rounded-xl bg-emerald-600 font-medium text-white"
      >
        ＋ 新增寄件
      </button>
      {shipments.data!.map((s) => (
        <ShipmentCard key={s.id} s={s} />
      ))}
      {shipments.data!.length === 0 && (
        <p className="text-center text-gray-500">還沒有寄件</p>
      )}
    </div>
  );
}
