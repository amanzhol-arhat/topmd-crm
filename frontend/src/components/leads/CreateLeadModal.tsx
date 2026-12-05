import { AlertCircle } from "lucide-react";
import { useState, type FormEvent } from "react";
import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { Input, Textarea } from "@/components/ui/input";
import { ApiError, createLead } from "@/lib/api";
import { CHANNELS, type CreateLeadResult, type LeadChannelId } from "@/types/crm";

interface CreateLeadModalProps {
  open: boolean;
  onClose: () => void;
  onCreated: (result: CreateLeadResult) => void;
}

const CHANNEL_OPTIONS: LeadChannelId[] = ["voice", "wa", "ig"];

export function CreateLeadModal({
  open,
  onClose,
  onCreated,
}: CreateLeadModalProps) {
  const [displayName, setDisplayName] = useState("");
  const [phone, setPhone] = useState("");
  const [igUsername, setIgUsername] = useState("");
  const [channel, setChannel] = useState<LeadChannelId>("wa");
  const [lastFilial, setLastFilial] = useState("");
  const [need, setNeed] = useState("");
  const [amountKzt, setAmountKzt] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const reset = () => {
    setDisplayName("");
    setPhone("");
    setIgUsername("");
    setChannel("wa");
    setLastFilial("");
    setNeed("");
    setAmountKzt("");
    setError(null);
  };

  const handleClose = () => {
    reset();
    onClose();
  };

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setError(null);

    if (!displayName.trim()) {
      setError("Укажите имя пациента");
      return;
    }
    if (!phone.trim() && !igUsername.trim()) {
      setError("Укажите телефон или Instagram-ник пациента");
      return;
    }
    if (!need.trim()) {
      setError("Опишите запрос пациента");
      return;
    }

    const parsedAmount = amountKzt.trim() ? Number(amountKzt.replace(/\s+/g, "")) : 0;
    if (Number.isNaN(parsedAmount) || parsedAmount < 0) {
      setError("Некорректная сумма в тенге");
      return;
    }

    setSubmitting(true);
    try {
      const result = await createLead({
        display_name: displayName.trim(),
        phone: phone.trim() || undefined,
        ig_username: igUsername.trim() || undefined,
        channel,
        last_filial: lastFilial.trim() || undefined,
        need: need.trim(),
        amount_kzt: Math.round(parsedAmount),
      });
      reset();
      onCreated(result);
    } catch (err) {
      if (err instanceof ApiError) {
        setError(err.message);
      } else {
        setError("Не удалось создать заявку");
      }
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Dialog
      open={open}
      onClose={handleClose}
      title="Новая заявка"
      subtitle="Если пациент уже обращался в последний час, обращение автоматически склеится с активной заявкой."
    >
      <form onSubmit={handleSubmit} className="space-y-3.5">
        {error && (
          <div
            role="alert"
            className="flex items-start gap-2 rounded-md border border-[#F8C6C6] bg-[#FDE8E8] px-3 py-2 text-xs text-[#B42323]"
          >
            <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" />
            <span>{error}</span>
          </div>
        )}

        <div className="space-y-1">
          <label
            htmlFor="create-lead-name"
            className="block text-xs font-medium text-[#33414E]"
          >
            ФИО пациента *
          </label>
          <Input
            id="create-lead-name"
            value={displayName}
            onChange={(e) => setDisplayName(e.target.value)}
            placeholder="Асель Кайратова"
          />
        </div>

        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <div className="space-y-1">
            <label
              htmlFor="create-lead-phone"
              className="block text-xs font-medium text-[#33414E]"
            >
              Телефон
            </label>
            <Input
              id="create-lead-phone"
              value={phone}
              onChange={(e) => setPhone(e.target.value)}
              placeholder="+7 (707) 888-99-00"
            />
          </div>
          <div className="space-y-1">
            <label
              htmlFor="create-lead-ig"
              className="block text-xs font-medium text-[#33414E]"
            >
              Instagram
            </label>
            <Input
              id="create-lead-ig"
              value={igUsername}
              onChange={(e) => setIgUsername(e.target.value)}
              placeholder="@asel_k"
            />
          </div>
        </div>

        <div className="space-y-1">
          <span className="block text-xs font-medium text-[#33414E]">
            Канал обращения *
          </span>
          <div className="flex flex-wrap gap-2">
            {CHANNEL_OPTIONS.map((id) => {
              const cfg = CHANNELS[id];
              const active = channel === id;
              return (
                <button
                  key={id}
                  type="button"
                  onClick={() => setChannel(id)}
                  style={
                    active
                      ? { backgroundColor: cfg.bg, color: cfg.fg, borderColor: cfg.fg }
                      : undefined
                  }
                  className={
                    active
                      ? "rounded-full border px-3 py-1 text-xs font-semibold cursor-pointer"
                      : "rounded-full border border-[#DCE3EA] bg-white px-3 py-1 text-xs text-[#5A6876] hover:bg-[#EEF2F6] cursor-pointer"
                  }
                >
                  {cfg.label}
                </button>
              );
            })}
          </div>
        </div>

        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <div className="space-y-1">
            <label
              htmlFor="create-lead-filial"
              className="block text-xs font-medium text-[#33414E]"
            >
              Филиал
            </label>
            <Input
              id="create-lead-filial"
              value={lastFilial}
              onChange={(e) => setLastFilial(e.target.value)}
              placeholder="Жетысу / Тлендиева / Абая — Манаса"
            />
          </div>
          <div className="space-y-1">
            <label
              htmlFor="create-lead-amount"
              className="block text-xs font-medium text-[#33414E]"
            >
              Сумма, ₸
            </label>
            <Input
              id="create-lead-amount"
              type="number"
              min="0"
              step="500"
              value={amountKzt}
              onChange={(e) => setAmountKzt(e.target.value)}
              placeholder="15000"
            />
          </div>
        </div>

        <div className="space-y-1">
          <label
            htmlFor="create-lead-need"
            className="block text-xs font-medium text-[#33414E]"
          >
            Запрос пациента *
          </label>
          <Textarea
            id="create-lead-need"
            value={need}
            onChange={(e) => setNeed(e.target.value)}
            placeholder="Приём терапевта и ОАК утром (филиал Жетысу)"
          />
        </div>

        <div className="flex items-center justify-end gap-2 border-t border-[#E6EBF0] pt-3">
          <Button type="button" variant="outline" onClick={handleClose}>
            Отмена
          </Button>
          <Button type="submit" disabled={submitting}>
            {submitting ? "Создаём..." : "Создать заявку"}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}
