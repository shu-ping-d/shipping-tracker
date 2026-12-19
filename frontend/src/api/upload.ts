import { apiFetch } from "./client";

export async function uploadPhoto(
  workspaceId: string,
  shipmentId: string,
  kind: "item" | "qr" | "proof",
  file: File,
) {
  const { uploadUrl, key } = await apiFetch<{ uploadUrl: string; key: string }>(
    `/api/workspaces/${workspaceId}/uploads/presign`,
    { method: "POST", body: JSON.stringify({ kind, contentType: file.type }) },
  );
  // PUT 打的是 RustFS 不是我們的 API：不帶 token，授權靠 presigned URL 本身。
  // Content-Type 必須和 presign 時填的一致，否則簽名驗證失敗。
  const res = await fetch(uploadUrl, {
    method: "PUT",
    headers: { "Content-Type": file.type },
    body: file,
  });
  if (!res.ok) throw new Error(`upload failed: ${res.status}`);
  await apiFetch(`/api/shipments/${shipmentId}/photos`, {
    method: "PATCH",
    body: JSON.stringify({ kind, key }),
  });
}
