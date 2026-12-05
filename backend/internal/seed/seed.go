package seed

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/crypto/bcrypt"

	"github.com/TopMDHealth/topmd-crm/backend/internal/db/sqlc"
)

const DefaultDemoPassword = "TopMD2026!"

// Options configures demo data seeding.
type Options struct {
	DemoPassword string
	BcryptCost   int
	Now          time.Time
}

// Summary reports how many entities were upserted by a seed run.
type Summary struct {
	Organizations int
	Users         int
	Projects      int
	Contacts      int
	Leads         int
	LeadEvents    int
	Dialogs       int
	Messages      int
	Tasks         int
}

// Seed populates the database with idempotent demo data matching the 112.html prototype.
// Re-running Seed updates existing seeded records in place without creating duplicates.
func Seed(ctx context.Context, q sqlc.Querier, opts Options) (Summary, error) {
	if opts.DemoPassword == "" {
		opts.DemoPassword = DefaultDemoPassword
	}
	if opts.BcryptCost == 0 {
		opts.BcryptCost = bcrypt.DefaultCost
	}
	now := opts.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}

	hashBytes, err := bcrypt.GenerateFromPassword([]byte(opts.DemoPassword), opts.BcryptCost)
	if err != nil {
		return Summary{}, fmt.Errorf("hash demo password: %w", err)
	}
	passwordHash := string(hashBytes)

	var summary Summary

	// 1. Organizations (3)
	orgs := []struct {
		id       string
		name     string
		settings map[string]any
	}{
		{
			id:   "rakhat",
			name: "Клиника «Рахат»",
			settings: map[string]any{
				"branches":       []string{"Жетысу", "Тлендиева", "Абая — Манаса"},
				"timezone":       "Asia/Almaty",
				"working_hours":  "08:00-20:00",
				"support_access": true,
			},
		},
		{
			id:   "ndda",
			name: "NDDA",
			settings: map[string]any{
				"branches":       []string{"Алматы (центр)"},
				"timezone":       "Asia/Almaty",
				"working_hours":  "09:00-19:00",
				"support_access": true,
			},
		},
		{
			id:   "topmd_internal",
			name: "TopMD",
			settings: map[string]any{
				"timezone":       "Asia/Almaty",
				"support_access": false,
			},
		},
	}

	for _, o := range orgs {
		rawSettings, err := json.Marshal(o.settings)
		if err != nil {
			return summary, fmt.Errorf("marshal settings for org %s: %w", o.id, err)
		}
		if _, err := q.UpsertOrganization(ctx, sqlc.UpsertOrganizationParams{
			ID:       o.id,
			Name:     o.name,
			Settings: rawSettings,
		}); err != nil {
			return summary, fmt.Errorf("upsert organization %s: %w", o.id, err)
		}
		summary.Organizations++
	}

	// 2. Users (5 — all RBAC roles covered)
	userSpecs := []struct {
		key      string
		id       string
		orgID    string
		email    string
		fullName string
		role     string
	}{
		{
			key:      "rakhat_operator",
			id:       "00000000-0000-4000-8000-000000000101",
			orgID:    "rakhat",
			email:    "operator@rakhat.kz",
			fullName: "Оператор 1 (Айгерим)",
			role:     "clinic_operator",
		},
		{
			key:      "rakhat_admin",
			id:       "00000000-0000-4000-8000-000000000102",
			orgID:    "rakhat",
			email:    "admin@rakhat.kz",
			fullName: "Администратор (Рахат)",
			role:     "clinic_admin",
		},
		{
			key:      "ndda_operator",
			id:       "00000000-0000-4000-8000-000000000103",
			orgID:    "ndda",
			email:    "operator@ndda.kz",
			fullName: "Оператор NDDA (Динара)",
			role:     "clinic_operator",
		},
		{
			key:      "topmd_team",
			id:       "00000000-0000-4000-8000-000000000104",
			orgID:    "topmd_internal",
			email:    "team@topmd.kz",
			fullName: "Команда TopMD (Архат)",
			role:     "topmd_team",
		},
		{
			key:      "topmd_support",
			id:       "00000000-0000-4000-8000-000000000105",
			orgID:    "topmd_internal",
			email:    "support@topmd.kz",
			fullName: "Поддержка TopMD (Алишер)",
			role:     "topmd_support",
		},
	}

	userIDs := make(map[string]pgtype.UUID, len(userSpecs))
	for _, u := range userSpecs {
		row, err := q.UpsertUserByEmail(ctx, sqlc.UpsertUserByEmailParams{
			ID:             mustUUID(u.id),
			OrganizationID: u.orgID,
			Email:          u.email,
			PasswordHash:   passwordHash,
			FullName:       u.fullName,
			Role:           u.role,
			IsActive:       true,
		})
		if err != nil {
			return summary, fmt.Errorf("upsert user %s: %w", u.email, err)
		}
		userIDs[u.key] = row.ID
		summary.Users++
	}

	// 3. Projects (6)
	projectSpecs := []struct {
		key           string
		id            string
		orgID         string
		name          string
		channel       string
		state         string
		tags          []string
		currentStatus string
		nextStep      string
	}{
		{
			key:           "rakhat_voice",
			id:            "00000000-0000-4000-8000-000000000201",
			orgID:         "rakhat",
			name:          "Голосовой агент (входящие)",
			channel:       "voice",
			state:         "prod",
			tags:          []string{"HubTalk", "Binotel", "1С"},
			currentStatus: "Принимает входящие звонки по 3 филиалам и формирует ночные перезвоны",
			nextStep:      "Подключить автоматическую сверку утренних перезвонов через Binotel",
		},
		{
			key:           "rakhat_wa",
			id:            "00000000-0000-4000-8000-000000000202",
			orgID:         "rakhat",
			name:          "WhatsApp-бот",
			channel:       "wa",
			state:         "prod",
			tags:          []string{"WhatsApp", "omnichannel", "1С"},
			currentStatus: "Записывает пациентов в 1С через topmd-middlelayer и переводит сложные кейсы на оператора",
			nextStep:      "Включить напоминания о подготовке к УЗИ за 12 часов до приёма",
		},
		{
			key:           "rakhat_ig",
			id:            "00000000-0000-4000-8000-000000000203",
			orgID:         "rakhat",
			name:          "Instagram Direct бот",
			channel:       "ig",
			state:         "test",
			tags:          []string{"Instagram", "omnichannel"},
			currentStatus: "Тестируем ответы по прайсам дерматологии и чек-апам",
			nextStep:      "Перевести в прод после проверки 50 диалогов оператором",
		},
		{
			key:           "rakhat_analytics",
			id:            "00000000-0000-4000-8000-000000000204",
			orgID:         "rakhat",
			name:          "Сквозная аналитика и сверка Binotel",
			channel:       "analytics",
			state:         "test",
			tags:          []string{"Binotel", "KPI", "1С"},
			currentStatus: "Сводим конверсию по каналам и сумму записей в тенге",
			nextStep:      "Автоматизировать еженедельный отчёт для управляющего",
		},
		{
			key:           "ndda_pilot",
			id:            "00000000-0000-4000-8000-000000000205",
			orgID:         "ndda",
			name:          "Пилот WhatsApp и Голос NDDA",
			channel:       "wa",
			state:         "pilot",
			tags:          []string{"WhatsApp", "Голос", "Пилот"},
			currentStatus: "Пилотный запуск на одном филиале, обучение оператора работе в CRM",
			nextStep:      "Утвердить актуальные слоты врачей и прайс-лист",
		},
		{
			key:           "topmd_crm_v1",
			id:            "00000000-0000-4000-8000-000000000206",
			orgID:         "topmd_internal",
			name:          "TopMD CRM v1 (платформа)",
			channel:       "internal",
			state:         "dev",
			tags:          []string{"Go", "React", "k3s"},
			currentStatus: "Сборка базовой схемы БД, RBAC, PII Masking и единого окна диалогов",
			nextStep:      "Выкатка первого релиза в k3s через Argo CD",
		},
	}

	projectIDs := make(map[string]pgtype.UUID, len(projectSpecs))
	for _, p := range projectSpecs {
		row, err := q.UpsertProject(ctx, sqlc.UpsertProjectParams{
			ID:             mustUUID(p.id),
			OrganizationID: p.orgID,
			Name:           p.name,
			Channel:        p.channel,
			State:          p.state,
			Tags:           p.tags,
			CurrentStatus:  p.currentStatus,
			NextStep:       p.nextStep,
		})
		if err != nil {
			return summary, fmt.Errorf("upsert project %s: %w", p.key, err)
		}
		projectIDs[p.key] = row.ID
		summary.Projects++
	}

	// 4. Contacts (12 — 10 for rakhat, 2 for ndda)
	contactSpecs := []struct {
		key         string
		id          string
		orgID       string
		displayName string
		phone       *string
		igUsername  *string
		language    string
		lastFilial  *string
	}{
		{
			key:         "c_1041",
			id:          "00000000-0000-4000-8000-000000000301",
			orgID:       "rakhat",
			displayName: "Айгуль Нурланова",
			phone:       strPtr("+77015550134"),
			language:    "ru",
			lastFilial:  strPtr("Жетысу"),
		},
		{
			key:         "c_1040",
			id:          "00000000-0000-4000-8000-000000000302",
			orgID:       "rakhat",
			displayName: "Марат Сериков",
			phone:       strPtr("+77072221040"),
			language:    "ru",
			lastFilial:  strPtr("Тлендиева"),
		},
		{
			key:         "c_1039",
			id:          "00000000-0000-4000-8000-000000000303",
			orgID:       "rakhat",
			displayName: "Аружан Касымова",
			igUsername:  strPtr("@aru_k"),
			language:    "ru",
			lastFilial:  strPtr("Абая — Манаса"),
		},
		{
			key:         "c_1038",
			id:          "00000000-0000-4000-8000-000000000304",
			orgID:       "rakhat",
			displayName: "Ерлан Токтаров",
			phone:       strPtr("+77013331038"),
			language:    "ru",
			lastFilial:  strPtr("Жетысу"),
		},
		{
			key:         "c_1037",
			id:          "00000000-0000-4000-8000-000000000305",
			orgID:       "rakhat",
			displayName: "Диана Алмасова",
			phone:       strPtr("+77024441037"),
			language:    "ru",
			lastFilial:  strPtr("Абая — Манаса"),
		},
		{
			key:         "c_1035",
			id:          "00000000-0000-4000-8000-000000000306",
			orgID:       "rakhat",
			displayName: "Нурбек Сапаров",
			phone:       strPtr("+77056661035"),
			language:    "kk",
			lastFilial:  strPtr("Тлендиева"),
		},
		{
			key:         "c_1033",
			id:          "00000000-0000-4000-8000-000000000307",
			orgID:       "rakhat",
			displayName: "Салтанат Бекова",
			phone:       strPtr("+77778881033"),
			language:    "ru",
			lastFilial:  strPtr("Жетысу"),
		},
		{
			key:         "c_1031",
			id:          "00000000-0000-4000-8000-000000000308",
			orgID:       "rakhat",
			displayName: "Тимур Искаков",
			phone:       strPtr("+77019991031"),
			language:    "ru",
			lastFilial:  strPtr("Абая — Манаса"),
		},
		{
			key:         "c_1029",
			id:          "00000000-0000-4000-8000-000000000309",
			orgID:       "rakhat",
			displayName: "Жанар Омарова",
			phone:       strPtr("+77471111029"),
			language:    "kk",
			lastFilial:  strPtr("Тлендиева"),
		},
		{
			key:         "c_1027",
			id:          "00000000-0000-4000-8000-000000000310",
			orgID:       "rakhat",
			displayName: "Алина Кожахметова",
			igUsername:  strPtr("@alina_almaty"),
			language:    "ru",
			lastFilial:  strPtr("Жетысу"),
		},
		{
			key:         "c_1026",
			id:          "00000000-0000-4000-8000-000000000311",
			orgID:       "ndda",
			displayName: "Бауыржан Есенов",
			phone:       strPtr("+77017771026"),
			language:    "ru",
			lastFilial:  strPtr("Алматы (центр)"),
		},
		{
			key:         "c_1025",
			id:          "00000000-0000-4000-8000-000000000312",
			orgID:       "ndda",
			displayName: "Мадина Жумабаева",
			phone:       strPtr("+77028881025"),
			language:    "ru",
			lastFilial:  strPtr("Алматы (центр)"),
		},
	}

	contactIDs := make(map[string]pgtype.UUID, len(contactSpecs))
	for _, c := range contactSpecs {
		row, err := q.UpsertContactByID(ctx, sqlc.UpsertContactByIDParams{
			ID:             mustUUID(c.id),
			OrganizationID: c.orgID,
			DisplayName:    c.displayName,
			Phone:          c.phone,
			IgUsername:     c.igUsername,
			Language:       c.language,
			LastFilial:     c.lastFilial,
		})
		if err != nil {
			return summary, fmt.Errorf("upsert contact %s: %w", c.key, err)
		}
		contactIDs[c.key] = row.ID
		summary.Contacts++
	}

	// 5. Leads (12: L-1041…L-1025; rakhat new+work+cb sum = 84 500 KZT)
	leadSpecs := []struct {
		code          string
		id            string
		orgID         string
		projectKey    string
		contactKey    string
		channel       string
		leadType      string
		status        string
		need          string
		aiSummary     string
		amountKzt     int32
		assigneeKey   string
		assigneeLabel string
		externalRef   *string
		ageMinutes    int
	}{
		{
			code:          "L-1041",
			id:            "00000000-0000-4000-8000-000000000401",
			orgID:         "rakhat",
			projectKey:    "rakhat_voice",
			contactKey:    "c_1041",
			channel:       "voice",
			leadType:      "Ночной перезвон",
			status:        "new",
			need:          "Приём терапевта и ОАК утром (филиал Жетысу)",
			aiSummary:     "Пациентка звонила в 22:40, температура 37.8. Просит записать к терапевту в филиал Жетысу на ближайшее утро и сдать общий анализ крови.",
			amountKzt:     15000,
			assigneeLabel: "Бот",
			ageMinutes:    45,
		},
		{
			code:          "L-1040",
			id:            "00000000-0000-4000-8000-000000000402",
			orgID:         "rakhat",
			projectKey:    "rakhat_wa",
			contactKey:    "c_1040",
			channel:       "wa",
			leadType:      "Перевод на оператора",
			status:        "new",
			need:          "УЗИ брюшной полости, уточняет подготовку и скидку (Тлендиева)",
			aiSummary:     "Написал в WhatsApp, спросил про подготовку к УЗИ и семейную скидку. Бот перевёл диалог на оператора.",
			amountKzt:     12500,
			assigneeLabel: "Бот",
			ageMinutes:    70,
		},
		{
			code:          "L-1039",
			id:            "00000000-0000-4000-8000-000000000403",
			orgID:         "rakhat",
			projectKey:    "rakhat_ig",
			contactKey:    "c_1039",
			channel:       "ig",
			leadType:      "Запись",
			status:        "new",
			need:          "Консультация дерматолога в субботу (Абая — Манаса)",
			aiSummary:     "Обращение в Instagram Direct от @aru_k. Интересует первичный приём дерматолога в субботу после 11:00.",
			amountKzt:     10000,
			assigneeLabel: "Бот",
			ageMinutes:    95,
		},
		{
			code:          "L-1038",
			id:            "00000000-0000-4000-8000-000000000404",
			orgID:         "rakhat",
			projectKey:    "rakhat_voice",
			contactKey:    "c_1038",
			channel:       "voice",
			leadType:      "Запись",
			status:        "work",
			need:          "Кардиолог + ЭКГ на завтра (филиал Жетысу)",
			aiSummary:     "Хочет совместить ЭКГ и консультацию кардиолога в один визит. Оператор уточняет свободное окно в 1С.",
			amountKzt:     18000,
			assigneeKey:   "rakhat_operator",
			assigneeLabel: "Оператор 1 (Айгерим)",
			ageMinutes:    140,
		},
		{
			code:          "L-1037",
			id:            "00000000-0000-4000-8000-000000000405",
			orgID:         "rakhat",
			projectKey:    "rakhat_wa",
			contactKey:    "c_1037",
			channel:       "wa",
			leadType:      "Отдел продаж",
			status:        "work",
			need:          "Пакет чек-ап «Женское здоровье» (Абая — Манаса)",
			aiSummary:     "Запросила состав чек-апа и стоимость по частям. Оператор отправил расчёт и ждёт подтверждение даты.",
			amountKzt:     14000,
			assigneeKey:   "rakhat_operator",
			assigneeLabel: "Оператор 1 (Айгерим)",
			ageMinutes:    190,
		},
		{
			code:          "L-1035",
			id:            "00000000-0000-4000-8000-000000000406",
			orgID:         "rakhat",
			projectKey:    "rakhat_voice",
			contactKey:    "c_1035",
			channel:       "voice",
			leadType:      "Ночной перезвон",
			status:        "cb",
			need:          "Педиатр на приём в клинику (Тлендиева)",
			aiSummary:     "Ночной звонок на казахском языке. Просил перезвонить после 10:00 для подтверждения записи ребёнка.",
			amountKzt:     9000,
			assigneeKey:   "rakhat_operator",
			assigneeLabel: "Оператор 1 (Айгерим)",
			ageMinutes:    260,
		},
		{
			code:          "L-1033",
			id:            "00000000-0000-4000-8000-000000000407",
			orgID:         "rakhat",
			projectKey:    "rakhat_wa",
			contactKey:    "c_1033",
			channel:       "wa",
			leadType:      "Перевод на оператора",
			status:        "cb",
			need:          "Перенос записи к ЛОРу на вечер (Жетысу)",
			aiSummary:     "Не успевает на 15:00, просит перенести визит на 18:30. Ждёт обратного звонка после освобождения слота.",
			amountKzt:     6000,
			assigneeKey:   "rakhat_operator",
			assigneeLabel: "Оператор 1 (Айгерим)",
			ageMinutes:    320,
		},
		{
			code:          "L-1031",
			id:            "00000000-0000-4000-8000-000000000408",
			orgID:         "rakhat",
			projectKey:    "rakhat_wa",
			contactKey:    "c_1031",
			channel:       "wa",
			leadType:      "Запись",
			status:        "done",
			need:          "Стоматолог-терапевт, лечение кариеса (Абая — Манаса)",
			aiSummary:     "Бот подобрал слот в 1С на 14:00, пациент подтвердил запись и получил напоминание.",
			amountKzt:     22000,
			assigneeLabel: "Бот",
			externalRef:   strPtr("1c-rakhat-20261205-1031"),
			ageMinutes:    410,
		},
		{
			code:          "L-1029",
			id:            "00000000-0000-4000-8000-000000000409",
			orgID:         "rakhat",
			projectKey:    "rakhat_voice",
			contactKey:    "c_1029",
			channel:       "voice",
			leadType:      "Ночной перезвон",
			status:        "nocall",
			need:          "Анализы на гормоны щитовидной железы (Тлендиева)",
			aiSummary:     "Две попытки перезвона по Binotel без ответа. Оставлено сообщение в WhatsApp.",
			amountKzt:     8500,
			assigneeKey:   "rakhat_operator",
			assigneeLabel: "Оператор 1 (Айгерим)",
			ageMinutes:    540,
		},
		{
			code:          "L-1027",
			id:            "00000000-0000-4000-8000-000000000410",
			orgID:         "rakhat",
			projectKey:    "rakhat_ig",
			contactKey:    "c_1027",
			channel:       "ig",
			leadType:      "Отдел продаж",
			status:        "ref",
			need:          "Уточняла стоимость МРТ, отложила визит",
			aiSummary:     "Спросила цену МРТ коленного сустава, решила обратиться после командировки.",
			amountKzt:     0,
			assigneeLabel: "Бот",
			ageMinutes:    680,
		},
		{
			code:          "L-1026",
			id:            "00000000-0000-4000-8000-000000000411",
			orgID:         "ndda",
			projectKey:    "ndda_pilot",
			contactKey:    "c_1026",
			channel:       "wa",
			leadType:      "Запись",
			status:        "new",
			need:          "Первичная консультация профильного специалиста NDDA",
			aiSummary:     "Пациент обратился в WhatsApp NDDA, запросил ближайший свободный слот и список документов.",
			amountKzt:     25000,
			assigneeLabel: "Бот",
			ageMinutes:    80,
		},
		{
			code:          "L-1025",
			id:            "00000000-0000-4000-8000-000000000412",
			orgID:         "ndda",
			projectKey:    "ndda_pilot",
			contactKey:    "c_1025",
			channel:       "voice",
			leadType:      "Перевод на оператора",
			status:        "work",
			need:          "Повторный приём и расшифровка результатов обследования",
			aiSummary:     "Голосовой агент принял звонок и перевёл карточку на оператора NDDA для подбора врача.",
			amountKzt:     19000,
			assigneeKey:   "ndda_operator",
			assigneeLabel: "Оператор NDDA (Динара)",
			ageMinutes:    210,
		},
	}

	leadIDs := make(map[string]pgtype.UUID, len(leadSpecs))
	leadOrgs := make(map[string]string, len(leadSpecs))
	for _, l := range leadSpecs {
		created := now.Add(-time.Duration(l.ageMinutes) * time.Minute)
		var assigneeID pgtype.UUID
		if l.assigneeKey != "" {
			assigneeID = userIDs[l.assigneeKey]
		}
		row, err := q.UpsertLeadByCode(ctx, sqlc.UpsertLeadByCodeParams{
			ID:             mustUUID(l.id),
			Code:           l.code,
			OrganizationID: l.orgID,
			ProjectID:      projectIDs[l.projectKey],
			ContactID:      contactIDs[l.contactKey],
			Channel:        l.channel,
			LeadType:       l.leadType,
			Status:         l.status,
			Need:           l.need,
			AiSummary:      l.aiSummary,
			AmountKzt:      l.amountKzt,
			AssigneeID:     assigneeID,
			AssigneeLabel:  l.assigneeLabel,
			ExternalRef:    l.externalRef,
			CreatedAt:      pgTimestamptz(created),
			UpdatedAt:      pgTimestamptz(created.Add(5 * time.Minute)),
		})
		if err != nil {
			return summary, fmt.Errorf("upsert lead %s: %w", l.code, err)
		}
		leadIDs[l.code] = row.ID
		leadOrgs[l.code] = l.orgID
		summary.Leads++
	}

	// 6. Lead Events (timeline entries for seeded leads)
	eventSpecs := []struct {
		id         string
		leadCode   string
		actorType  string
		actorKey   string
		kind       string
		body       string
		metadata   map[string]any
		ageMinutes int
	}{
		{
			id:         "00000000-0000-4000-8000-000000000501",
			leadCode:   "L-1041",
			actorType:  "bot",
			kind:       "Звонок голосового агента",
			body:       "Принят ночной звонок (HubTalk), собрана заявка на приём терапевта в филиале Жетысу.",
			metadata:   map[string]any{"channel": "voice", "filial": "Жетысу"},
			ageMinutes: 45,
		},
		{
			id:         "00000000-0000-4000-8000-000000000502",
			leadCode:   "L-1041",
			actorType:  "system",
			kind:       "Сверка с Binotel",
			body:       "Утренний перезвон ещё не выполнен, задача поставлена оператору клиники.",
			metadata:   map[string]any{"binotel_callback": false},
			ageMinutes: 30,
		},
		{
			id:         "00000000-0000-4000-8000-000000000503",
			leadCode:   "L-1040",
			actorType:  "bot",
			kind:       "Эскалация из WhatsApp",
			body:       "Пациент запросил уточнение по семейной скидке — диалог переведён в статус «Нужен оператор».",
			metadata:   map[string]any{"channel": "wa"},
			ageMinutes: 70,
		},
		{
			id:         "00000000-0000-4000-8000-000000000504",
			leadCode:   "L-1039",
			actorType:  "bot",
			kind:       "Обращение Instagram Direct",
			body:       "Бот @aru_k предложил свободные окна к дерматологу в субботу.",
			metadata:   map[string]any{"channel": "ig", "ig_username": "@aru_k"},
			ageMinutes: 95,
		},
		{
			id:         "00000000-0000-4000-8000-000000000505",
			leadCode:   "L-1038",
			actorType:  "bot",
			kind:       "Звонок голосового агента",
			body:       "Зафиксирован запрос на кардиолога + ЭКГ в филиале Жетысу.",
			metadata:   map[string]any{"channel": "voice"},
			ageMinutes: 140,
		},
		{
			id:         "00000000-0000-4000-8000-000000000506",
			leadCode:   "L-1038",
			actorType:  "operator",
			actorKey:   "rakhat_operator",
			kind:       "Смена этапа",
			body:       "Заявка взята в работу оператором Айгерим.",
			metadata:   map[string]any{"from": "new", "to": "work"},
			ageMinutes: 120,
		},
		{
			id:         "00000000-0000-4000-8000-000000000507",
			leadCode:   "L-1037",
			actorType:  "operator",
			actorKey:   "rakhat_operator",
			kind:       "Комментарий оператора",
			body:       "Отправлена программа чек-апа «Женское здоровье» и предварительная стоимость 14 000 ₸.",
			metadata:   map[string]any{"amount_kzt": 14000},
			ageMinutes: 175,
		},
		{
			id:         "00000000-0000-4000-8000-000000000508",
			leadCode:   "L-1035",
			actorType:  "system",
			kind:       "Сверка с Binotel",
			body:       "Запланирован повторный перезвон пациенту после 10:00.",
			metadata:   map[string]any{"status": "cb"},
			ageMinutes: 240,
		},
		{
			id:         "00000000-0000-4000-8000-000000000509",
			leadCode:   "L-1033",
			actorType:  "operator",
			actorKey:   "rakhat_operator",
			kind:       "Смена этапа",
			body:       "Переведено в «Перезвонить» до освобождения вечернего окна к ЛОРу.",
			metadata:   map[string]any{"from": "work", "to": "cb"},
			ageMinutes: 300,
		},
		{
			id:         "00000000-0000-4000-8000-000000000510",
			leadCode:   "L-1031",
			actorType:  "bot",
			kind:       "Запись в 1С",
			body:       "Создана запись через topmd-middlelayer (ref: 1c-rakhat-20261205-1031).",
			metadata:   map[string]any{"external_ref": "1c-rakhat-20261205-1031"},
			ageMinutes: 390,
		},
		{
			id:         "00000000-0000-4000-8000-000000000511",
			leadCode:   "L-1029",
			actorType:  "operator",
			actorKey:   "rakhat_operator",
			kind:       "Смена этапа",
			body:       "Не дозвонились с 2 попыток, отправлено напоминание в WhatsApp.",
			metadata:   map[string]any{"to": "nocall"},
			ageMinutes: 500,
		},
		{
			id:         "00000000-0000-4000-8000-000000000512",
			leadCode:   "L-1027",
			actorType:  "bot",
			kind:       "Смена этапа",
			body:       "Пациентка отложила запись на МРТ после командировки.",
			metadata:   map[string]any{"to": "ref"},
			ageMinutes: 650,
		},
		{
			id:         "00000000-0000-4000-8000-000000000513",
			leadCode:   "L-1026",
			actorType:  "bot",
			kind:       "Сообщение WhatsApp",
			body:       "Входящая заявка NDDA из WhatsApp, ожидает подтверждения слота.",
			metadata:   map[string]any{"channel": "wa"},
			ageMinutes: 80,
		},
		{
			id:         "00000000-0000-4000-8000-000000000514",
			leadCode:   "L-1025",
			actorType:  "operator",
			actorKey:   "ndda_operator",
			kind:       "Смена этапа",
			body:       "Оператор NDDA приняла заявку в работу.",
			metadata:   map[string]any{"from": "new", "to": "work"},
			ageMinutes: 195,
		},
	}

	for _, e := range eventSpecs {
		rawMeta, err := json.Marshal(e.metadata)
		if err != nil {
			return summary, fmt.Errorf("marshal event metadata %s: %w", e.id, err)
		}
		var actorID pgtype.UUID
		if e.actorKey != "" {
			actorID = userIDs[e.actorKey]
		}
		if _, err := q.UpsertLeadEvent(ctx, sqlc.UpsertLeadEventParams{
			ID:             mustUUID(e.id),
			LeadID:         leadIDs[e.leadCode],
			OrganizationID: leadOrgs[e.leadCode],
			ActorType:      e.actorType,
			ActorID:        actorID,
			Kind:           e.kind,
			Body:           e.body,
			Metadata:       rawMeta,
			CreatedAt:      pgTimestamptz(now.Add(-time.Duration(e.ageMinutes) * time.Minute)),
		}); err != nil {
			return summary, fmt.Errorf("upsert lead event %s: %w", e.id, err)
		}
		summary.LeadEvents++
	}

	// 7. Dialogs (5) & Messages (14)
	type msgSpec struct {
		id         string
		senderType string
		senderKey  string
		body       string
		ageMinutes int
	}
	dialogSpecs := []struct {
		key            string
		id             string
		orgID          string
		contactKey     string
		leadCode       string
		channel        string
		externalChatID string
		state          string
		messages       []msgSpec
	}{
		{
			key:            "dlg_ig_aru",
			id:             "00000000-0000-4000-8000-000000000601",
			orgID:          "rakhat",
			contactKey:     "c_1039",
			leadCode:       "L-1039",
			channel:        "ig",
			externalChatID: "ig:@aru_k",
			state:          "bot",
			messages: []msgSpec{
				{
					id:         "00000000-0000-4000-8000-000000000701",
					senderType: "patient",
					body:       "Здравствуйте! Есть ли запись к дерматологу на субботу в филиал на Абая — Манаса?",
					ageMinutes: 95,
				},
				{
					id:         "00000000-0000-4000-8000-000000000702",
					senderType: "bot",
					body:       "Здравствуйте! В субботу в филиале Абая — Манаса свободны окна в 11:30 и 14:00. Стоимость приёма — 10 000 ₸. Какое время вам удобно?",
					ageMinutes: 93,
				},
				{
					id:         "00000000-0000-4000-8000-000000000703",
					senderType: "patient",
					body:       "Давайте на 11:30, пожалуйста.",
					ageMinutes: 90,
				},
			},
		},
		{
			key:            "dlg_wa_marat",
			id:             "00000000-0000-4000-8000-000000000602",
			orgID:          "rakhat",
			contactKey:     "c_1040",
			leadCode:       "L-1040",
			channel:        "wa",
			externalChatID: "wa:77072221040",
			state:          "need_operator",
			messages: []msgSpec{
				{
					id:         "00000000-0000-4000-8000-000000000704",
					senderType: "patient",
					body:       "Добрый день, хочу записаться на УЗИ брюшной полости на Тлендиева. Есть ли семейная скидка?",
					ageMinutes: 72,
				},
				{
					id:         "00000000-0000-4000-8000-000000000705",
					senderType: "bot",
					body:       "Подключаю администратора клиники «Рахат», чтобы уточнить условия семейной скидки и подобрать слот.",
					ageMinutes: 70,
				},
			},
		},
		{
			key:            "dlg_voice_aigul",
			id:             "00000000-0000-4000-8000-000000000603",
			orgID:          "rakhat",
			contactKey:     "c_1041",
			leadCode:       "L-1041",
			channel:        "voice",
			externalChatID: "voice:hubtalk-1041",
			state:          "night_callback",
			messages: []msgSpec{
				{
					id:         "00000000-0000-4000-8000-000000000706",
					senderType: "patient",
					body:       "[Расшифровка звонка] Здравствуйте, у меня температура 37.8, можно записаться к терапевту на Жетысу завтра с утра?",
					ageMinutes: 46,
				},
				{
					id:         "00000000-0000-4000-8000-000000000707",
					senderType: "bot",
					body:       "Я передала вашу заявку на утренний перезвон в филиал Жетысу. Администратор свяжется с вами с 08:30.",
					ageMinutes: 45,
				},
			},
		},
		{
			key:            "dlg_wa_timur",
			id:             "00000000-0000-4000-8000-000000000604",
			orgID:          "rakhat",
			contactKey:     "c_1031",
			leadCode:       "L-1031",
			channel:        "wa",
			externalChatID: "wa:77019991031",
			state:          "closed_by_bot",
			messages: []msgSpec{
				{
					id:         "00000000-0000-4000-8000-000000000708",
					senderType: "patient",
					body:       "Нужна запись к стоматологу-терапевту на сегодня днём.",
					ageMinutes: 415,
				},
				{
					id:         "00000000-0000-4000-8000-000000000709",
					senderType: "bot",
					body:       "Вы записаны к стоматологу-терапевту сегодня на 14:00 (Абая — Манаса). Номер записи в 1С: 1c-rakhat-20261205-1031.",
					ageMinutes: 410,
				},
			},
		},
		{
			key:            "dlg_wa_ndda",
			id:             "00000000-0000-4000-8000-000000000605",
			orgID:          "ndda",
			contactKey:     "c_1026",
			leadCode:       "L-1026",
			channel:        "wa",
			externalChatID: "wa:77017771026",
			state:          "need_operator",
			messages: []msgSpec{
				{
					id:         "00000000-0000-4000-8000-000000000710",
					senderType: "patient",
					body:       "Здравствуйте! Подскажите ближайшую дату первичной консультации в NDDA.",
					ageMinutes: 82,
				},
				{
					id:         "00000000-0000-4000-8000-000000000711",
					senderType: "bot",
					body:       "Передаю ваш запрос оператору NDDA для подбора удобного времени.",
					ageMinutes: 80,
				},
			},
		},
	}

	for _, d := range dialogSpecs {
		lastMsg := d.messages[len(d.messages)-1]
		dlg, err := q.UpsertDialog(ctx, sqlc.UpsertDialogParams{
			ID:             mustUUID(d.id),
			OrganizationID: d.orgID,
			ContactID:      contactIDs[d.contactKey],
			LeadID:         leadIDs[d.leadCode],
			Channel:        d.channel,
			ExternalChatID: d.externalChatID,
			State:          d.state,
			LastMessage:    lastMsg.body,
			LastMessageAt:  pgTimestamptz(now.Add(-time.Duration(lastMsg.ageMinutes) * time.Minute)),
		})
		if err != nil {
			return summary, fmt.Errorf("upsert dialog %s: %w", d.key, err)
		}
		summary.Dialogs++

		for _, m := range d.messages {
			var senderID pgtype.UUID
			if m.senderKey != "" {
				senderID = userIDs[m.senderKey]
			}
			if _, err := q.UpsertMessage(ctx, sqlc.UpsertMessageParams{
				ID:             mustUUID(m.id),
				DialogID:       dlg.ID,
				OrganizationID: d.orgID,
				SenderType:     m.senderType,
				SenderID:       senderID,
				Body:           m.body,
				CreatedAt:      pgTimestamptz(now.Add(-time.Duration(m.ageMinutes) * time.Minute)),
			}); err != nil {
				return summary, fmt.Errorf("upsert message %s: %w", m.id, err)
			}
			summary.Messages++
		}
	}

	// 8. Tasks (7 — 4 clinic callbacks/follow-ups, 3 internal dev/PM tasks)
	taskSpecs := []struct {
		id            string
		orgID         string
		projectKey    string
		leadCode      string
		scope         string
		title         string
		assigneeKey   string
		assigneeLabel string
		dueOffset     time.Duration
		isDone        bool
	}{
		{
			id:            "00000000-0000-4000-8000-000000000801",
			orgID:         "rakhat",
			projectKey:    "rakhat_voice",
			leadCode:      "L-1041",
			scope:         "clinic",
			title:         "Перезвонить по ночной заявке L-1041 (филиал Жетысу)",
			assigneeKey:   "rakhat_operator",
			assigneeLabel: "Оператор 1 (Айгерим)",
			dueOffset:     -14 * time.Hour,
			isDone:        false,
		},
		{
			id:            "00000000-0000-4000-8000-000000000802",
			orgID:         "rakhat",
			projectKey:    "rakhat_voice",
			leadCode:      "L-1035",
			scope:         "clinic",
			title:         "Сверить перезвон в Binotel и подтвердить слот L-1035",
			assigneeKey:   "rakhat_operator",
			assigneeLabel: "Оператор 1 (Айгерим)",
			dueOffset:     -3 * time.Hour,
			isDone:        false,
		},
		{
			id:            "00000000-0000-4000-8000-000000000803",
			orgID:         "rakhat",
			projectKey:    "rakhat_voice",
			leadCode:      "L-1038",
			scope:         "clinic",
			title:         "Отправить памятку подготовки к ЭКГ пациенту L-1038",
			assigneeKey:   "rakhat_operator",
			assigneeLabel: "Оператор 1 (Айгерим)",
			dueOffset:     20 * time.Hour,
			isDone:        false,
		},
		{
			id:            "00000000-0000-4000-8000-000000000804",
			orgID:         "ndda",
			projectKey:    "ndda_pilot",
			leadCode:      "L-1026",
			scope:         "clinic",
			title:         "Перезвонить пациенту NDDA по заявке L-1026",
			assigneeKey:   "ndda_operator",
			assigneeLabel: "Оператор NDDA (Динара)",
			dueOffset:     4 * time.Hour,
			isDone:        false,
		},
		{
			id:            "00000000-0000-4000-8000-000000000805",
			orgID:         "rakhat",
			projectKey:    "rakhat_voice",
			scope:         "internal",
			title:         "Настроить маппинг слотов 1С для филиала Тлендиева",
			assigneeKey:   "topmd_team",
			assigneeLabel: "Команда TopMD (Архат)",
			dueOffset:     -6 * time.Hour,
			isDone:        false,
		},
		{
			id:            "00000000-0000-4000-8000-000000000806",
			orgID:         "topmd_internal",
			projectKey:    "topmd_crm_v1",
			scope:         "internal",
			title:         "Подключить вебхук сверки перезвонов Binotel для клиник",
			assigneeKey:   "topmd_team",
			assigneeLabel: "Команда TopMD (Архат)",
			dueOffset:     24 * time.Hour,
			isDone:        false,
		},
		{
			id:            "00000000-0000-4000-8000-000000000807",
			orgID:         "topmd_internal",
			projectKey:    "topmd_crm_v1",
			scope:         "internal",
			title:         "Провести ревью прайсов и расписания врачей пилота NDDA",
			assigneeKey:   "topmd_team",
			assigneeLabel: "Команда TopMD (Архат)",
			dueOffset:     72 * time.Hour,
			isDone:        true,
		},
	}

	for _, t := range taskSpecs {
		var leadID pgtype.UUID
		if t.leadCode != "" {
			leadID = leadIDs[t.leadCode]
		}
		if _, err := q.UpsertTask(ctx, sqlc.UpsertTaskParams{
			ID:             mustUUID(t.id),
			OrganizationID: t.orgID,
			ProjectID:      projectIDs[t.projectKey],
			LeadID:         leadID,
			Scope:          t.scope,
			Title:          t.title,
			AssigneeID:     userIDs[t.assigneeKey],
			AssigneeLabel:  t.assigneeLabel,
			DueAt:          pgTimestamptz(now.Add(t.dueOffset)),
			IsDone:         t.isDone,
		}); err != nil {
			return summary, fmt.Errorf("upsert task %s: %w", t.id, err)
		}
		summary.Tasks++
	}

	return summary, nil
}

func mustUUID(s string) pgtype.UUID {
	var u pgtype.UUID
	if err := u.Scan(s); err != nil {
		panic(fmt.Sprintf("invalid static seed uuid %q: %v", s, err))
	}
	return u
}

func pgTimestamptz(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t.UTC(), Valid: true}
}

func strPtr(s string) *string {
	return &s
}
