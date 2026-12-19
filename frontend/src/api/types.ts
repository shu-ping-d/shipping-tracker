export type ShipmentStatus = "pending" | "shipped" | "done";

export interface User {
  id: string;
  username: string;
  displayName: string;
  createdAt: string;
}

export interface Workspace {
  id: string;
  name: string;
  role: "owner" | "member";
}

export interface Me {
  user: User;
  workspaces: Workspace[];
}

export interface Summary {
  unsettledShipmentCount: number;
  unsettledPayCents: number;
  unsettledExpenseCount: number;
  unsettledExpenseCents: number;
  unsettledTotalCents: number;
  pendingCount: number;
  shippedCount: number;
  todayDoneCount: number;
}

export interface Shipment {
  id: string;
  workspaceId: string;
  title: string | null; // 名稱選填，沒填就是 null，顯示「未命名物品」
  note: string;
  status: ShipmentStatus;
  itemPhotoKey: string | null;
  qrPhotoKey: string | null;
  proofPhotoKey: string | null;
  // 第 5 步加的短效連結；key 是 null 時這裡也會是 null 或缺席
  photoUrls?: {
    item: string | null;
    qr: string | null;
    proof: string | null;
  };
  feeCents: number;
  shipmentDate: string;
  completedAt: string | null;
  settlementId: string | null;
  createdBy: string;
  createdAt: string;
  updatedAt: string;
}
