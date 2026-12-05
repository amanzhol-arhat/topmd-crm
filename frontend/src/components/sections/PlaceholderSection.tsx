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

const SECTION_COPY: Record<Exclude<NavSectionId, "leads">, SectionInfo> = {
  dialogs: {
    title: "Диалоги (Открытые линии)",
    stageBadge: "В работе · CRM-7",
    isV2: false,
    description:
      "Единая лента обращений из WhatsApp, Instagram и голосового бота с реалтайм-обновлением (SSE) и перехватом диалога у ИИ-агента.",
    items: [
      "Статусы диалогов: бот, нужен оператор, ночной перезвон, закрыт ботом",
      "Перехват диалога оператором в один клик и отправка ответа пациенту",
      "Привязка диалога к карточке заявки и склейка повторов",
    ],
  },
  contacts: {
    title: "Контакты",
    stageBadge: "В работе · CRM-8",
    isV2: false,
    description:
      "Единая база пациентов клиники с историей всех обращений, типом приёма из 1С и контролем PII Masking для поддержки TopMD.",
    items: [
      "Карточка пациента: телефон, Instagram, язык, последний филиал",
      "История всех заявок и записей пациента в 1С",
      "Журнал раскрытий PII (`audit_logs`) для администраторов клиники",
    ],
  },
  projects: {
    title: "Проекты внедрения",
    stageBadge: "В работе · CRM-8",
    isV2: false,
    description:
      "Карточки проектов внедрения клиник («Рахат», NDDA) со статусами запуска (`prod`, `test`, `pilot`, `dev`) и сводными счётчиками.",
    items: [
      "Статус интеграции с 1С, WhatsApp, Instagram и телефонией",
      "Счётчики активных заявок и открытых задач по каждому проекту",
      "Отдельный обзор для внутренней команды TopMD Health",
    ],
  },
  tasks: {
    title: "Задачи",
    stageBadge: "В работе · CRM-8",
    isV2: false,
    description:
      "Чек-лист задач с дедлайнами, подсветкой просрочек и строгим разделением контуров `clinic` и `internal`.",
    items: [
      "Операторские задачи по заявкам и перезвонам (`scope = clinic`)",
      "Внутренние задачи внедрения TopMD (`scope = internal`)",
      "Живой бейдж просроченных задач в левом меню",
    ],
  },
  analytics: {
    title: "Аналитика",
    stageBadge: "В работе · CRM-8",
    isV2: false,
    description:
      "Ключевые метрики воронки: конверсия в запись 1С, распределение по этапам и каналам, пересчитываемые на лету.",
    items: [
      "4 KPI-карточки: всего заявок, конверсия, сумма в работе, записано на сумму",
      "Гистограммы заявок по этапам канбана и каналам (Голос / WhatsApp / Instagram)",
      "Сверка ночных перезвонов и эффективности ИИ-бота",
    ],
  },
  automation: {
    title: "Автоматизация",
    stageBadge: "Следующий этап",
    isV2: true,
    description:
      "Конструктор правил и автоматических сценариев обработки заявок (таблица `automation_rules` уже заложена в схеме БД).",
    items: [
      "Ночной перезвон: автосоздание задачи на 09:00 для звонков с 22:00 до 08:00",
      "Напоминания пациенту в WhatsApp за 24 часа и за 2 часа до приёма в 1С",
      "Авто-эскалация диалога на оператора при запросе врача или негативе",
      "Авто-смена этапа канбана при подтверждении или отмене визита в 1С",
    ],
  },
  documents: {
    title: "Документы",
    stageBadge: "Следующий этап",
    isV2: true,
    description:
      "Централизованное хранилище договоров, актов и шаблонов документов клиники (таблица `documents` готова в схеме БД).",
    items: [
      "Договоры с клиниками и приложения по тарифам TopMD Health",
      "Счета и ежемесячные акты выполненных работ",
      "Шаблоны информированного согласия пациента на обработку ПДн (РК)",
      "Хранение вложений и выгрузка реестра заявок",
    ],
  },
  kb: {
    title: "База знаний",
    stageBadge: "Следующий этап",
    isV2: true,
    description:
      "Справочник клиники для операторов и ИИ-агентов (таблица `kb_items` уже заложена в схеме БД).",
    items: [
      "Каталог врачей, специализаций и филиалов с синхронизацией из 1С",
      "Актуальный прайс-лист услуг и анализов в тенге (₸)",
      "Правила ответов голосового и чат-бота по подготовке к приёмам",
      "Скрипты операторов по отработке возражений и переносу записи",
    ],
  },
};

interface PlaceholderSectionProps {
  section: Exclude<NavSectionId, "leads">;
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
                <Sparkles className="h-5 w-5 text-[#1769C2]" />
              ) : (
                <Clock className="h-5 w-5 text-[#1769C2]" />
              )}
              <CardTitle className="text-lg">{info.title}</CardTitle>
            </div>
            <Badge variant={info.isV2 ? "neutral" : "default"}>
              {info.stageBadge}
            </Badge>
          </CardHeader>
          <CardContent className="space-y-5">
            <p className="text-sm leading-relaxed text-[#33414E]">
              {info.description}
            </p>

            <div className="rounded-lg border border-[#E6EBF0] bg-[#F8FAFC] p-4">
              <div className="mb-2.5 text-xs font-semibold tracking-wide text-[#5A6876] uppercase">
                {info.isV2
                  ? "Что войдёт в следующий этап (v2)"
                  : "Запланированный функционал раздела"}
              </div>
              <ul className="space-y-2">
                {info.items.map((item) => (
                  <li
                    key={item}
                    className="flex items-start gap-2.5 text-sm text-[#1B2733]"
                  >
                    <CheckCircle2 className="mt-0.5 h-4 w-4 shrink-0 text-[#23955B]" />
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
