import {
  ArrowLeft,
  CheckCircle2,
  Clock,
  Sparkles,
} from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import type { NavSectionId } from "@/types/crm";

interface SectionInfo {
  title: string;
  stageBadge: string;
  isV2: boolean;
  description: string;
  items: string[];
}

const SECTION_COPY: Record<
  Exclude<NavSectionId, "leads" | "dialogs" | "contacts" | "staff">,
  SectionInfo
> = {
  projects: {
    title: "Проекты внедрения",
    stageBadge: "Скоро",
    isV2: false,
    description:
      "Карточки проектов внедрения клиник со статусами запуска и сводными счётчиками обращений.",
    items: [
      "Статус интеграции с 1С, WhatsApp, Instagram и телефонией",
      "Счётчики активных заявок и открытых задач по каждому проекту",
      "Отдельный обзор для внутренней команды TopMD Health",
    ],
  },
  tasks: {
    title: "Задачи",
    stageBadge: "Скоро",
    isV2: false,
    description:
      "Список рабочих задач с дедлайнами, подсветкой просрочек и разделением задач клиники и команды внедрения.",
    items: [
      "Задачи операторов по заявкам и перезвонам пациентов",
      "Внутренние задачи команды внедрения TopMD Health",
      "Счётчик просроченных задач в левом меню",
    ],
  },
  analytics: {
    title: "Аналитика",
    stageBadge: "Скоро",
    isV2: false,
    description:
      "Ключевые показатели работы клиники: конверсия в запись 1С, распределение обращений по этапам и каналам.",
    items: [
      "Сводные карточки: всего заявок, конверсия, сумма в работе, записано на сумму",
      "Распределение заявок по этапам воронки и каналам связи",
      "Сверка ночных перезвонов и работы голосового помощника",
    ],
  },
  automation: {
    title: "Автоматизация",
    stageBadge: "Скоро",
    isV2: true,
    description:
      "Настройка автоматических сценариев обработки обращений, напоминаний пациентам и правил перезвона.",
    items: [
      "Ночной перезвон: автоматическая задача на 09:00 для звонков с 22:00 до 08:00",
      "Напоминания пациенту в WhatsApp за 24 часа и за 2 часа до приёма в 1С",
      "Автоматическая передача диалога оператору при запросе врача или жалобе",
      "Обновление этапа заявки при подтверждении или отмене визита в 1С",
    ],
  },
  documents: {
    title: "Документы",
    stageBadge: "Скоро",
    isV2: true,
    description:
      "Хранилище договоров, актов и шаблонов документов клиники с разграничением доступа по ролям.",
    items: [
      "Договоры с клиниками и приложения по тарифам TopMD Health",
      "Счета и ежемесячные акты выполненных работ",
      "Шаблоны информированного согласия пациента на обработку персональных данных (РК)",
      "Хранение вложений и выгрузка реестра обращений",
    ],
  },
  kb: {
    title: "База знаний",
    stageBadge: "Скоро",
    isV2: true,
    description:
      "Единый справочник клиники для операторов колл-центра и голосовых/текстовых ИИ-помощников.",
    items: [
      "Каталог врачей, специализаций и филиалов с синхронизацией из 1С",
      "Актуальный прайс-лист услуг и анализов в тенге (₸)",
      "Правила подготовки пациентов к приёмам и обследованиям",
      "Подсказки для операторов по частым вопросам и переносу записи",
    ],
  },
};

interface PlaceholderSectionProps {
  section: Exclude<NavSectionId, "leads" | "dialogs" | "contacts" | "staff">;
  onBackToLeads?: () => void;
  canViewLeads?: boolean;
}

export function PlaceholderSection({
  section,
  onBackToLeads,
  canViewLeads = true,
}: PlaceholderSectionProps) {
  const info = SECTION_COPY[section];

  return (
    <div className="flex-1 overflow-y-auto p-6">
      <div className="mx-auto max-w-3xl">
        <Card>
          <CardHeader className="flex flex-row items-center justify-between gap-4">
            <div className="flex items-center gap-2.5">
              {info.isV2 ? (
                <Sparkles className="h-5 w-5 text-primary" />
              ) : (
                <Clock className="h-5 w-5 text-primary" />
              )}
              <CardTitle className="text-lg">{info.title}</CardTitle>
            </div>
            <Badge variant={info.isV2 ? "neutral" : "default"}>
              {info.stageBadge}
            </Badge>
          </CardHeader>
          <CardContent className="space-y-5">
            <p className="text-sm leading-relaxed text-body">
              {info.description}
            </p>

            <div className="rounded-xl border border-primary/15 bg-surface-subtle p-4">
              <div className="mb-2.5 text-[11px] font-semibold tracking-widest text-muted uppercase">
                {info.isV2
                  ? "Что войдёт в следующий этап (v2)"
                  : "Запланированный функционал раздела"}
              </div>
              <ul className="space-y-2">
                {info.items.map((item) => (
                  <li
                    key={item}
                    className="flex items-start gap-2.5 text-sm text-ink"
                  >
                    <CheckCircle2 className="mt-0.5 h-4 w-4 shrink-0 text-success" />
                    <span>{item}</span>
                  </li>
                ))}
              </ul>
            </div>

            {canViewLeads && onBackToLeads && (
              <div className="flex justify-end">
                <Button variant="outline" size="sm" onClick={onBackToLeads}>
                  <ArrowLeft className="h-3.5 w-3.5" />
                  Вернуться к заявкам
                </Button>
              </div>
            )}
          </CardContent>
        </Card>
      </div>
    </div>
  );
}
