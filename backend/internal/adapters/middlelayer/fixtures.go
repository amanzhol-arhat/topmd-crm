package middlelayer

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// defaultFixtureSlots lists standard 30-minute clinic appointment windows in Asia/Almaty.
var defaultFixtureSlots = []string{
	"09:00", "09:30", "10:00", "10:30", "11:00", "11:30",
	"14:00", "14:30", "15:00", "15:30", "16:00", "16:30",
}

// fixtureDataset is the demo 1C catalog of one clinic (organization_id).
type fixtureDataset struct {
	branches     []Branch
	doctors      []Doctor
	appointments []Appointment
	// seq is the starting appointment sequence (keeps demo external_ref values distinct per clinic).
	seq int
}

// fixtureDatasets holds isolated demo 1C catalogs per clinic. Doctor and branch IDs never overlap
// between clinics, so a doctor_id of one clinic is unknown (400 doctor_not_found) in another.
var fixtureDatasets = map[string]fixtureDataset{
	"rakhat": {
		branches: []Branch{
			{ID: "zhetysu", Name: "Жетысу", Address: "мкр. Жетысу-3, 2А, Алматы"},
			{ID: "tlendieva", Name: "Тлендиева", Address: "ул. Тлендиева, 256, Алматы"},
			{ID: "abaya-manasa", Name: "Абая — Манаса", Address: "пр. Абая, 58А, Алматы"},
		},
		doctors: []Doctor{
			{ID: "doc-therapist-01", Name: "Смирнова Елена Владимировна", Specialty: "Терапевт", BranchID: "zhetysu", BranchName: "Жетысу", PriceKZT: 15000, DurationMin: 30},
			{ID: "doc-cardio-01", Name: "Нургалиев Кайрат Болатович", Specialty: "Кардиолог", BranchID: "zhetysu", BranchName: "Жетысу", PriceKZT: 18000, DurationMin: 30},
			{ID: "doc-uzi-01", Name: "Ахметова Гульмира Сериковна", Specialty: "Врач УЗИ", BranchID: "tlendieva", BranchName: "Тлендиева", PriceKZT: 12500, DurationMin: 30},
			{ID: "doc-pediatr-01", Name: "Сатпаева Айнур Ерлановна", Specialty: "Педиатр", BranchID: "tlendieva", BranchName: "Тлендиева", PriceKZT: 14000, DurationMin: 30},
			{ID: "doc-derm-01", Name: "Касымбекова Динара Маратовна", Specialty: "Дерматолог", BranchID: "abaya-manasa", BranchName: "Абая — Манаса", PriceKZT: 10000, DurationMin: 30},
			{ID: "doc-stomat-01", Name: "Ибрагимов Арман Талгатович", Specialty: "Стоматолог", BranchID: "abaya-manasa", BranchName: "Абая — Манаса", PriceKZT: 22000, DurationMin: 30},
		},
		appointments: []Appointment{
			{
				AppointmentID: "1c-rakhat-20261205-1031",
				DoctorID:      "doc-stomat-01",
				DoctorName:    "Ибрагимов Арман Талгатович",
				BranchID:      "abaya-manasa",
				BranchName:    "Абая — Манаса",
				Date:          "2026-12-05",
				Time:          "14:00",
				Timezone:      TimezoneAlmaty,
				PatientName:   "Тимур Искаков",
				PatientPhone:  "+77019991031",
				Status:        "booked",
				Comment:       EnsureBookingCommentMarkers("Стоматолог-терапевт, лечение кариеса"),
			},
		},
		seq: 1050,
	},
	"ndda": {
		branches: []Branch{
			{ID: "ndda-main", Name: "NDDA — Основной корпус"},
			{ID: "ndda-diag", Name: "NDDA — Диагностика"},
		},
		doctors: []Doctor{
			{ID: "ndda-doc-neuro-01", Name: "Жумабаева Алия Канатовна", Specialty: "Невролог", BranchID: "ndda-main", BranchName: "NDDA — Основной корпус", PriceKZT: 16000, DurationMin: 30},
			{ID: "ndda-doc-endo-01", Name: "Оспанов Ерлан Маратович", Specialty: "Эндокринолог", BranchID: "ndda-main", BranchName: "NDDA — Основной корпус", PriceKZT: 17000, DurationMin: 30},
			{ID: "ndda-doc-mrt-01", Name: "Бекова Сауле Асылбековна", Specialty: "Врач МРТ", BranchID: "ndda-diag", BranchName: "NDDA — Диагностика", PriceKZT: 25000, DurationMin: 30},
		},
		seq: 2050,
	},
}

// FixtureOrganizations returns the sorted organization IDs that have demo 1C fixtures.
func FixtureOrganizations() []string {
	ids := make([]string, 0, len(fixtureDatasets))
	for id := range fixtureDatasets {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// FixturesClient is a thread-safe in-memory MiddlelayerClient backed by the demo 1C catalog of exactly
// one clinic. Active when CRM_SOURCE=fixtures so local dev and QA work without external 1C network calls.
// Each clinic gets its own instance, so slots, idempotency keys and appointments never cross clinics.
type FixturesClient struct {
	mu          sync.RWMutex
	orgID       string
	loc         *time.Location
	now         func() time.Time
	branches    []Branch
	doctors     []Doctor
	doctorsByID map[string]Doctor

	// bookedSlots maps "doctorID|YYYY-MM-DD|HH:MM" -> appointmentID for active bookings.
	bookedSlots map[string]string
	// byIdempotency maps idempotencyKey -> BookResponse for strict idempotency replay.
	byIdempotency map[string]BookResponse
	// appointments maps appointmentID -> Appointment.
	appointments map[string]Appointment
	seq          int
}

// NewFixturesClient builds a FixturesClient for the demo Rakhat clinic (organization_id = "rakhat").
func NewFixturesClient() *FixturesClient {
	client, err := NewFixturesClientForOrg("rakhat")
	if err != nil {
		panic(err)
	}
	return client
}

// NewFixturesClientForOrg builds an isolated FixturesClient for one clinic's demo 1C catalog.
func NewFixturesClientForOrg(orgID string) (*FixturesClient, error) {
	id := strings.TrimSpace(orgID)
	dataset, ok := fixtureDatasets[id]
	if !ok {
		return nil, fmt.Errorf("%w: no 1C fixtures for organization %q", ErrIntegrationNotConfigured, id)
	}

	loc := AlmatyLocation()
	branches := append([]Branch(nil), dataset.branches...)
	doctors := append([]Doctor(nil), dataset.doctors...)

	byID := make(map[string]Doctor, len(doctors))
	for _, d := range doctors {
		byID[d.ID] = d
	}

	bookedSlots := make(map[string]string, len(dataset.appointments))
	appointments := make(map[string]Appointment, len(dataset.appointments))
	for _, appt := range dataset.appointments {
		appointments[appt.AppointmentID] = appt
		if appt.Status == "booked" {
			bookedSlots[slotKey(appt.DoctorID, appt.Date, appt.Time)] = appt.AppointmentID
		}
	}

	return &FixturesClient{
		orgID:         id,
		loc:           loc,
		now:           func() time.Time { return time.Now().In(loc) },
		branches:      branches,
		doctors:       doctors,
		doctorsByID:   byID,
		bookedSlots:   bookedSlots,
		byIdempotency: make(map[string]BookResponse),
		appointments:  appointments,
		seq:           dataset.seq,
	}, nil
}

// OrganizationID returns the clinic this fixtures client serves.
func (c *FixturesClient) OrganizationID() string {
	return c.orgID
}

// GetCatalog returns demo branches and doctors filtered by branch/filial, specialty, or free-text query.
func (c *FixturesClient) GetCatalog(ctx context.Context, filter CatalogFilter) (CatalogResponse, error) {
	if err := ctx.Err(); err != nil {
		return CatalogResponse{}, err
	}

	c.mu.RLock()
	defer c.mu.RUnlock()

	branchFilter := strings.ToLower(strings.TrimSpace(filter.BranchID))
	filialFilter := strings.ToLower(strings.TrimSpace(filter.Filial))
	specFilter := strings.ToLower(strings.TrimSpace(filter.Specialty))
	queryFilter := strings.ToLower(strings.TrimSpace(filter.Query))

	doctors := make([]Doctor, 0, len(c.doctors))
	for _, d := range c.doctors {
		if branchFilter != "" && strings.ToLower(d.BranchID) != branchFilter {
			continue
		}
		if filialFilter != "" &&
			!strings.Contains(strings.ToLower(d.BranchName), filialFilter) &&
			strings.ToLower(d.BranchID) != filialFilter {
			continue
		}
		if specFilter != "" && !strings.Contains(strings.ToLower(d.Specialty), specFilter) {
			continue
		}
		if queryFilter != "" &&
			!strings.Contains(strings.ToLower(d.Name), queryFilter) &&
			!strings.Contains(strings.ToLower(d.Specialty), queryFilter) &&
			!strings.Contains(strings.ToLower(d.BranchName), queryFilter) {
			continue
		}
		doctors = append(doctors, d)
	}

	branches := make([]Branch, len(c.branches))
	copy(branches, c.branches)

	return CatalogResponse{
		Branches: branches,
		Doctors:  doctors,
		Timezone: TimezoneAlmaty,
		Source:   "fixtures",
	}, nil
}

// GetAvailability returns upcoming available dates (default: 5 days starting today in Asia/Almaty).
func (c *FixturesClient) GetAvailability(ctx context.Context, req AvailabilityRequest) (AvailabilityResponse, error) {
	if err := ctx.Err(); err != nil {
		return AvailabilityResponse{}, err
	}

	startDate := c.now()
	startDate = time.Date(startDate.Year(), startDate.Month(), startDate.Day(), 0, 0, 0, 0, c.loc)
	if strings.TrimSpace(req.DateFrom) != "" {
		parsed, err := ValidateDate(req.DateFrom)
		if err != nil {
			return AvailabilityResponse{}, err
		}
		startDate = parsed
	}
	endDate := startDate.AddDate(0, 0, 4)
	if strings.TrimSpace(req.DateTo) != "" {
		parsed, err := ValidateDate(req.DateTo)
		if err != nil {
			return AvailabilityResponse{}, err
		}
		endDate = parsed
	}
	if endDate.Before(startDate) {
		return AvailabilityResponse{}, &APIError{
			Err:        ErrValidation,
			StatusCode: 400,
			Code:       "invalid_date_range",
			Message:    "dateTo must be on or after dateFrom",
		}
	}

	c.mu.RLock()
	defer c.mu.RUnlock()

	branchFilter := strings.ToLower(strings.TrimSpace(req.BranchID))
	specFilter := strings.ToLower(strings.TrimSpace(req.Specialty))
	docFilter := strings.TrimSpace(req.DoctorID)

	items := make([]DoctorAvailability, 0, len(c.doctors))
	for _, d := range c.doctors {
		if docFilter != "" && d.ID != docFilter {
			continue
		}
		if branchFilter != "" && strings.ToLower(d.BranchID) != branchFilter {
			continue
		}
		if specFilter != "" && !strings.Contains(strings.ToLower(d.Specialty), specFilter) {
			continue
		}

		dates := make([]string, 0, 5)
		nextSlot := ""
		for cur := startDate; !cur.After(endDate) && len(dates) < 14; cur = cur.AddDate(0, 0, 1) {
			dateStr := cur.Format("2006-01-02")
			for _, st := range defaultFixtureSlots {
				if _, taken := c.bookedSlots[slotKey(d.ID, dateStr, st)]; !taken {
					dates = append(dates, dateStr)
					if nextSlot == "" {
						nextSlot = fmt.Sprintf("%s %s", dateStr, st)
					}
					break
				}
			}
		}

		items = append(items, DoctorAvailability{
			DoctorID:       d.ID,
			DoctorName:     d.Name,
			BranchID:       d.BranchID,
			BranchName:     d.BranchName,
			Specialty:      d.Specialty,
			AvailableDates: dates,
			NextSlot:       nextSlot,
		})
	}

	return AvailabilityResponse{
		Timezone: TimezoneAlmaty,
		Items:    items,
	}, nil
}

// GetSlots returns time slots for doctorID on date (YYYY-MM-DD in Asia/Almaty).
func (c *FixturesClient) GetSlots(ctx context.Context, doctorID, date string) (SlotsResponse, error) {
	if err := ctx.Err(); err != nil {
		return SlotsResponse{}, err
	}

	docID := strings.TrimSpace(doctorID)
	if docID == "" {
		return SlotsResponse{}, &APIError{
			Err:        ErrValidation,
			StatusCode: 400,
			Code:       "missing_doctor",
			Message:    "doctor parameter is required",
		}
	}

	var parsedDate time.Time
	if strings.TrimSpace(date) == "" {
		now := c.now()
		parsedDate = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, c.loc)
	} else {
		var err error
		parsedDate, err = ValidateDate(date)
		if err != nil {
			return SlotsResponse{}, err
		}
	}
	dateStr := parsedDate.Format("2006-01-02")

	c.mu.RLock()
	defer c.mu.RUnlock()

	doc, ok := c.doctorsByID[docID]
	if !ok {
		return SlotsResponse{}, &APIError{
			Err:        ErrValidation,
			StatusCode: 400,
			Code:       "doctor_not_found",
			Message:    "unknown doctor id",
		}
	}

	dur := time.Duration(doc.DurationMin) * time.Minute
	if dur <= 0 {
		dur = 30 * time.Minute
	}

	slots := make([]Slot, 0, len(defaultFixtureSlots))
	for _, startStr := range defaultFixtureSlots {
		h, m, _ := ValidateSlotTime(startStr)
		startDT := time.Date(parsedDate.Year(), parsedDate.Month(), parsedDate.Day(), h, m, 0, 0, c.loc)
		endDT := startDT.Add(dur)
		_, taken := c.bookedSlots[slotKey(doc.ID, dateStr, startStr)]

		slots = append(slots, Slot{
			Start:     startStr,
			End:       endDT.Format("15:04"),
			DateTime:  startDT.Format(time.RFC3339),
			Available: !taken,
		})
	}

	return SlotsResponse{
		DoctorID:   doc.ID,
		DoctorName: doc.Name,
		BranchID:   doc.BranchID,
		BranchName: doc.BranchName,
		Date:       dateStr,
		Timezone:   TimezoneAlmaty,
		Slots:      slots,
	}, nil
}

// Book reserves a slot in memory with idempotencyKey replay and slot conflict detection.
func (c *FixturesClient) Book(ctx context.Context, req BookRequest) (BookResponse, error) {
	if err := ctx.Err(); err != nil {
		return BookResponse{}, &APIError{
			Err:          ErrBookTimeoutUncertain,
			Code:         "book_timeout_uncertain",
			Message:      "booking context cancelled",
			RetryAllowed: false,
		}
	}

	if err := validateBookRequest(&req); err != nil {
		return BookResponse{}, err
	}

	// Defense in depth against mis-routing: this instance serves exactly one clinic.
	if reqOrg := strings.TrimSpace(req.OrganizationID); reqOrg != "" && reqOrg != c.orgID {
		return BookResponse{}, &APIError{
			Err:        ErrValidation,
			StatusCode: 400,
			Code:       "organization_mismatch",
			Message:    "booking request organization does not match this 1C integration",
		}
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	// Strict idempotency: same idempotencyKey returns the original booking result.
	if prev, exists := c.byIdempotency[req.IdempotencyKey]; exists {
		prev.Deduplicated = true
		return prev, nil
	}

	doc, ok := c.doctorsByID[req.DoctorID]
	if !ok {
		return BookResponse{}, &APIError{
			Err:        ErrValidation,
			StatusCode: 400,
			Code:       "doctor_not_found",
			Message:    "unknown doctor id",
		}
	}

	if !isKnownFixtureSlot(req.Time) {
		return BookResponse{}, &APIError{
			Err:        ErrValidation,
			StatusCode: 400,
			Code:       "slot_not_found",
			Message:    "requested slot is outside clinic schedule",
		}
	}

	key := slotKey(doc.ID, req.Date, req.Time)
	if _, taken := c.bookedSlots[key]; taken {
		return BookResponse{
			OK:        false,
			ErrorCode: "slot_taken",
			Message:   "Время уже занято",
		}, &APIError{
			Err:          ErrBookingRejected,
			StatusCode:   200,
			Code:         "slot_taken",
			Message:      "Время уже занято",
			RetryAllowed: false,
		}
	}

	c.seq++
	dateCompact := strings.ReplaceAll(req.Date, "-", "")
	appointmentID := fmt.Sprintf("1c-%s-%s-%d", c.orgID, dateCompact, c.seq)
	comment := EnsureBookingCommentMarkers(req.Comment)

	appt := Appointment{
		AppointmentID: appointmentID,
		DoctorID:      doc.ID,
		DoctorName:    doc.Name,
		BranchID:      doc.BranchID,
		BranchName:    doc.BranchName,
		Date:          req.Date,
		Time:          req.Time,
		Timezone:      TimezoneAlmaty,
		PatientName:   strings.TrimSpace(req.PatientName),
		PatientPhone:  NormalizePhoneDigits(req.PatientPhone),
		Status:        "booked",
		Comment:       comment,
	}

	resp := BookResponse{
		OK:             true,
		AppointmentID:  appointmentID,
		ExternalRef:    appointmentID,
		IdempotencyKey: req.IdempotencyKey,
		Status:         "booked",
		DoctorID:       doc.ID,
		DoctorName:     doc.Name,
		BranchID:       doc.BranchID,
		BranchName:     doc.BranchName,
		Date:           req.Date,
		Time:           req.Time,
		Timezone:       TimezoneAlmaty,
	}

	c.bookedSlots[key] = appointmentID
	c.appointments[appointmentID] = appt
	c.byIdempotency[req.IdempotencyKey] = resp

	return resp, nil
}

// Cancel cancels an existing fixture appointment and releases its slot.
func (c *FixturesClient) Cancel(ctx context.Context, req CancelRequest) (CancelResponse, error) {
	if err := ctx.Err(); err != nil {
		return CancelResponse{}, err
	}

	apptID := strings.TrimSpace(req.AppointmentID)
	if apptID == "" {
		return CancelResponse{}, &APIError{
			Err:        ErrValidation,
			StatusCode: 400,
			Code:       "missing_appointment_id",
			Message:    "appointmentId is required",
		}
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	appt, exists := c.appointments[apptID]
	if !exists {
		return CancelResponse{
			OK:        false,
			ErrorCode: "appointment_not_found",
			Message:   "Запись не найдена в 1С",
		}, &APIError{
			Err:        ErrBookingRejected,
			StatusCode: 200,
			Code:       "appointment_not_found",
			Message:    "Запись не найдена в 1С",
		}
	}

	if appt.Status != "cancelled" {
		appt.Status = "cancelled"
		c.appointments[apptID] = appt
		delete(c.bookedSlots, slotKey(appt.DoctorID, appt.Date, appt.Time))
		for k, resp := range c.byIdempotency {
			if resp.AppointmentID == apptID {
				delete(c.byIdempotency, k)
			}
		}
	}

	return CancelResponse{
		OK:            true,
		AppointmentID: apptID,
		Status:        "cancelled",
	}, nil
}

// GetAppointments returns all fixture appointments for the given patient phone.
func (c *FixturesClient) GetAppointments(ctx context.Context, phone string) (AppointmentsResponse, error) {
	if err := ctx.Err(); err != nil {
		return AppointmentsResponse{}, err
	}

	norm := NormalizePhoneDigits(phone)
	if norm == "" {
		return AppointmentsResponse{}, &APIError{
			Err:        ErrValidation,
			StatusCode: 400,
			Code:       "missing_phone",
			Message:    "phone is required",
		}
	}

	c.mu.RLock()
	defer c.mu.RUnlock()

	items := make([]Appointment, 0)
	for _, appt := range c.appointments {
		if appt.PatientPhone == norm {
			items = append(items, appt)
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Date != items[j].Date {
			return items[i].Date < items[j].Date
		}
		if items[i].Time != items[j].Time {
			return items[i].Time < items[j].Time
		}
		return items[i].AppointmentID < items[j].AppointmentID
	})

	return AppointmentsResponse{
		Phone:    norm,
		Timezone: TimezoneAlmaty,
		Items:    items,
	}, nil
}

func validateBookRequest(req *BookRequest) error {
	req.IdempotencyKey = strings.TrimSpace(req.IdempotencyKey)
	req.DoctorID = strings.TrimSpace(req.DoctorID)
	req.BranchID = strings.TrimSpace(req.BranchID)
	req.Date = strings.TrimSpace(req.Date)
	req.Time = strings.TrimSpace(req.Time)
	req.PatientName = strings.TrimSpace(req.PatientName)
	req.PatientPhone = NormalizePhoneDigits(req.PatientPhone)
	req.ServiceName = strings.TrimSpace(req.ServiceName)
	req.Comment = EnsureBookingCommentMarkers(req.Comment)

	if req.IdempotencyKey == "" {
		return &APIError{
			Err:        ErrValidation,
			StatusCode: 400,
			Code:       "missing_idempotency_key",
			Message:    "idempotencyKey is required",
		}
	}
	if req.DoctorID == "" {
		return &APIError{
			Err:        ErrValidation,
			StatusCode: 400,
			Code:       "missing_doctor",
			Message:    "doctorId is required",
		}
	}
	if _, err := ValidateDate(req.Date); err != nil {
		return err
	}
	if _, _, err := ValidateSlotTime(req.Time); err != nil {
		return err
	}
	if req.PatientPhone == "" {
		return &APIError{
			Err:        ErrValidation,
			StatusCode: 400,
			Code:       "missing_phone",
			Message:    "patientPhone is required",
		}
	}
	return nil
}

func slotKey(doctorID, date, slotTime string) string {
	return doctorID + "|" + date + "|" + slotTime
}

func isKnownFixtureSlot(slotTime string) bool {
	for _, s := range defaultFixtureSlots {
		if s == slotTime {
			return true
		}
	}
	return false
}
