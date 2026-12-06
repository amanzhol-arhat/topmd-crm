package httpapi

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/TopMDHealth/topmd-crm/backend/internal/service"
)

// RouterOptions configures the HTTP router.
type RouterOptions struct {
	Health        *service.HealthService
	Auth          *service.AuthService
	Users         *service.UserService
	Contacts      *service.ContactService
	Tasks         *service.TaskService
	Projects      *service.ProjectService
	Analytics     *service.AnalyticsService
	Leads         *service.LeadService
	Booking       *service.BookingService
	Dialogs       *service.DialogService
	Webhooks      *service.WebhookService
	Realtime      *service.RealtimeService
	WebhookSecret string
	Source        string
	CookieSecure  bool
	StaticDir     string
}

// NewRouter creates the chi HTTP router for TopMD CRM.
func NewRouter(opts RouterOptions) http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(PIISafeRequestLogger)
	r.Use(middleware.Recoverer)

	hh := &healthHandler{svc: opts.Health}
	ah := &authHandler{svc: opts.Auth, cookieSecure: opts.CookieSecure}
	uh := &userHandler{svc: opts.Users, cookieSecure: opts.CookieSecure}
	ch := &contactHandler{svc: opts.Contacts}
	th := &taskHandler{svc: opts.Tasks}
	ph := &projectHandler{svc: opts.Projects}
	anh := &analyticsHandler{svc: opts.Analytics}
	lh := &leadHandler{svc: opts.Leads}
	bh := &bookingHandler{svc: opts.Booking}
	dh := &dialogHandler{svc: opts.Dialogs}
	wh := &webhookHandler{svc: opts.Webhooks, source: opts.Source}
	rh := &realtimeHandler{svc: opts.Realtime}

	// Long-lived SSE stream mounted without the 30s request timeout middleware.
	r.Group(func(sse chi.Router) {
		sse.Use(AuthMiddleware(opts.Auth))
		sse.With(RequireRoles(
			service.RoleClinicOperator,
			service.RoleClinicAdmin,
			service.RoleTopMDSupport,
		)).Get("/api/events/stream", rh.Stream)
	})

	// Standard request/response routes guarded by a 30s timeout.
	r.Group(func(std chi.Router) {
		std.Use(middleware.Timeout(30 * time.Second))

		std.Get("/healthz", hh.ServeHTTP)
		std.Get("/api/health", hh.ServeHTTP)

		std.Route("/api", func(api chi.Router) {
			api.Post("/auth/login", ah.Login)
			api.Post("/auth/logout", ah.Logout)
			api.Get("/auth/action-token", uh.InspectActionToken)
			api.Post("/auth/setup-password", uh.SetupPasswordWithToken)

			api.With(RequireWebhookSecret(opts.WebhookSecret)).Route("/webhooks", func(wr chi.Router) {
				wr.Post("/omnichannel", wh.Omnichannel)
				wr.Post("/voice", wh.Voice)
				wr.Post("/binotel", wh.Binotel)
			})

			if opts.Source == "fixtures" {
				api.Post("/dev/simulate-webhook", wh.Simulate)
			}

			api.Group(func(authed chi.Router) {
				authed.Use(AuthMiddleware(opts.Auth))

				authed.Get("/auth/me", ah.Me)
				authed.Post("/auth/password", uh.ChangeOwnPassword)

				authed.With(RequireRoles(
					service.RoleClinicAdmin,
					service.RoleClinicOperator,
					service.RoleTopMDTeam,
				)).Get("/users", uh.List)

				authed.With(RequireRoles(service.RoleClinicAdmin)).Group(func(ur chi.Router) {
					ur.Post("/users", uh.Create)
					ur.Patch("/users/{id}", uh.Update)
					ur.Post("/users/{id}/reset-password", uh.ResetPassword)
				})

				authed.With(RequireRoles(
					service.RoleClinicOperator,
					service.RoleClinicAdmin,
					service.RoleTopMDSupport,
				)).Group(func(cr chi.Router) {
					cr.Get("/contacts", ch.List)
					cr.Get("/contacts/{id}", ch.Get)
				})

				authed.With(RequireRoles(
					service.RoleClinicOperator,
					service.RoleClinicAdmin,
				)).Patch("/contacts/{id}", ch.Update)

				authed.With(RequireRoles(service.RoleTopMDSupport)).
					Post("/contacts/{id}/reveal", ch.Reveal)

				authed.With(RequireRoles(
					service.RoleClinicOperator,
					service.RoleClinicAdmin,
					service.RoleTopMDTeam,
				)).Group(func(tr chi.Router) {
					tr.Get("/tasks", th.List)
					tr.Get("/tasks/{id}", th.Get)
					tr.Post("/tasks", th.Create)
					tr.Patch("/tasks/{id}", th.Update)
					tr.Post("/tasks/{id}/toggle", th.Toggle)
					tr.Delete("/tasks/{id}", th.Delete)

					tr.Get("/projects", ph.List)
				})

				authed.With(RequireRoles(service.RoleTopMDTeam)).Group(func(pr chi.Router) {
					pr.Post("/projects", ph.Create)
					pr.Patch("/projects/{id}", ph.Update)
				})

				authed.With(RequireRoles(
					service.RoleClinicOperator,
					service.RoleClinicAdmin,
					service.RoleTopMDTeam,
					service.RoleTopMDSupport,
				)).Get("/analytics/summary", anh.Summary)

				authed.With(RequireRoles(service.RoleClinicAdmin)).
					Get("/audit-logs", ch.ListAuditLogs)

				authed.With(RequireRoles(
					service.RoleClinicOperator,
					service.RoleClinicAdmin,
					service.RoleTopMDSupport,
				)).Group(func(lr chi.Router) {
					lr.Get("/leads", lh.List)
					lr.Get("/leads/{id}", lh.Get)
				})

				authed.With(RequireRoles(
					service.RoleClinicOperator,
					service.RoleClinicAdmin,
				)).Group(func(lr chi.Router) {
					lr.Post("/leads", lh.Create)
					lr.Patch("/leads/{id}", lh.Update)
					lr.Post("/leads/{id}/take", lh.Take)
					lr.Post("/leads/{id}/done", lh.Done)
					lr.Post("/leads/{id}/nocall", lh.NoCall)
					lr.Post("/leads/{id}/callback", lh.Callback)
					lr.Post("/leads/{id}/comments", lh.AddComment)
					lr.Post("/dialogs/{id}/lead", lh.CreateFromDialog)
					lr.Post("/leads/{id}/book", bh.BookLead)
					lr.Post("/leads/{id}/booking/cancel", bh.CancelBooking)
					lr.Post("/leads/{id}/booking/reschedule", bh.RescheduleBooking)

					lr.Get("/1c/catalog", bh.Catalog)
					lr.Get("/1c/slots", bh.Slots)
				})

				authed.With(RequireRoles(
					service.RoleClinicOperator,
					service.RoleClinicAdmin,
					service.RoleTopMDSupport,
				)).Group(func(dr chi.Router) {
					dr.Get("/dialogs", dh.List)
					dr.Get("/dialogs/{id}/messages", dh.Messages)
				})

				authed.With(RequireRoles(
					service.RoleClinicOperator,
					service.RoleClinicAdmin,
				)).Group(func(dr chi.Router) {
					dr.Post("/dialogs/{id}/takeover", dh.Takeover)
					dr.Post("/dialogs/{id}/messages", dh.SendMessage)
					dr.Post("/dialogs/{id}/release", dh.Release)
				})
			})
		})
	})

	if opts.StaticDir != "" {
		if info, err := os.Stat(opts.StaticDir); err == nil && info.IsDir() {
			r.Get("/*", spaFileServer(opts.StaticDir))
		}
	}

	return r
}

func spaFileServer(dir string) http.HandlerFunc {
	fs := http.FileServer(http.Dir(dir))
	indexPath := filepath.Join(dir, "index.html")

	return func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			http.NotFound(w, r)
			return
		}
		clean := filepath.Clean(strings.TrimPrefix(r.URL.Path, "/"))
		target := filepath.Join(dir, clean)
		if info, err := os.Stat(target); err == nil && !info.IsDir() {
			if clean == "index.html" {
				w.Header().Set("Cache-Control", "no-cache")
			}
			fs.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, indexPath)
	}
}
