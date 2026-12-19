import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { apiFetch, ApiError } from "../api/client";
import { uploadPhoto } from "../api/upload";
import type { Shipment } from "../api/types";

function PhotoPicker({
  label,
  file,
  onChange,
}: {
  label: string;
  file: File | null;
  onChange: (f: File | null) => void;
}) {
  return (
    <label className="block">
      <span className="mb-1 block text-sm text-gray-600">{label}</span>
      {file ? (
        <img
          src={URL.createObjectURL(file)}
          alt=""
          className="h-32 w-full rounded-xl object-cover"
        />
      ) : (
        <div className="flex h-32 items-center justify-center rounded-xl border-2 border-dashed text-gray-400">
          點此選照片
        </div>
      )}
      <input
        type="file"
        accept="image/*"
        className="hidden"
        onChange={(e) => onChange(e.target.files?.[0] ?? null)}
      />
    </label>
  );
}

export default function NewShipmentPage({
  workspaceId,
  onDone,
  onCancel,
}: {
  workspaceId: string;
  onDone: () => void;
  onCancel: () => void;
}) {
  const [title, setTitle] = useState("");
  const [note, setNote] = useState("");
  const [itemFile, setItemFile] = useState<File | null>(null);
  const [qrFile, setQrFile] = useState<File | null>(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const queryClient = useQueryClient();

  async function handleSubmit(e: React.FormEvent) {
    e.preventDefault();
    setError("");
    setLoading(true);
    try {
      const shipment = await apiFetch<Shipment>(
        `/api/workspaces/${workspaceId}/shipments`,
        {
          method: "POST",
          body: JSON.stringify({
            title: title.trim() === "" ? null : title.trim(),
            note,
          }),
        },
      );
      if (itemFile)
        await uploadPhoto(workspaceId, shipment.id, "item", itemFile);
      if (qrFile) await uploadPhoto(workspaceId, shipment.id, "qr", qrFile);
      await queryClient.invalidateQueries({
        queryKey: ["shipments", workspaceId],
      });
      await queryClient.invalidateQueries({
        queryKey: ["summary", workspaceId],
      });
      onDone();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "建立失敗，請再試一次");
    } finally {
      setLoading(false);
    }
  }

  return (
    <div className="mx-auto min-h-screen max-w-md bg-gray-50 p-4">
      <h1 className="mb-4 text-xl font-bold">新增寄件</h1>
      <form onSubmit={handleSubmit} className="flex flex-col gap-4">
        <PhotoPicker
          label="物品照片（選填）"
          file={itemFile}
          onChange={setItemFile}
        />
        <PhotoPicker label="QR code 照片" file={qrFile} onChange={setQrFile} />
        <input
          value={title}
          onChange={(e) => setTitle(e.target.value)}
          placeholder="物品名稱（選填）"
          className="h-12 rounded-xl border px-4"
        />
        <input
          value={note}
          onChange={(e) => setNote(e.target.value)}
          placeholder="備註"
          className="h-12 rounded-xl border px-4"
        />
        {error && <p className="text-sm text-red-600">{error}</p>}
        <button
          disabled={loading}
          className="h-12 rounded-xl bg-emerald-600 font-medium text-white disabled:opacity-50"
        >
          {loading ? "建立中…" : "建立寄件"}
        </button>
        <button
          type="button"
          onClick={onCancel}
          className="h-12 rounded-xl border"
        >
          取消
        </button>
      </form>
    </div>
  );
}
