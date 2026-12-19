import type { Shipment } from "../api/types";
import { formatMoney } from "../api/client";

const statusStyle = {
  pending: "bg-amber-100 text-amber-800",
  shipped: "bg-blue-100 text-blue-800",
  done: "bg-emerald-100 text-emerald-800",
};
const statusLabel = { pending: "待寄出", shipped: "待回傳", done: "已完成" };

export default function ShipmentCard({ s }: { s: Shipment }) {
  const thumb = s.photoUrls?.item ?? s.photoUrls?.qr;
  return (
    <div className="flex items-center gap-3 rounded-2xl bg-white p-3 shadow-sm">
      {thumb ? (
        <img src={thumb} alt="" className="h-14 w-14 rounded-xl object-cover" />
      ) : (
        <div className="h-14 w-14 rounded-xl bg-gray-100" />
      )}
      <div className="min-w-0 flex-1">
        <p className="truncate font-medium">{s.title ?? "未命名物品"}</p>
        <p className="text-sm text-gray-500">{s.shipmentDate.slice(0, 10)}</p>
      </div>
      <div className="text-right">
        <span
          className={`rounded-full px-2 py-1 text-xs ${statusStyle[s.status]}`}
        >
          {statusLabel[s.status]}
        </span>
        <p className="mt-1 font-medium">{formatMoney(s.feeCents)}</p>
      </div>
    </div>
  );
}
