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
	Health       *service.HealthService
	Auth         *service.AuthService
	Contacts     *service.ContactService
	Tasks        *service.TaskService
	Leads        *service.LeadService
	Booking      *service.BookingService
	CookieSecure bool
	StaticDir    string
}

// NewRouter creates the chi HTTP router for TopMD CRM.
func NewRouter(opts RouterOptions) http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(PIISafeRequestLogger)
	r.Use(middleware.Recoverer)
	r.Use(middleware.Timeout(30 * time.Second))

	hh := &healthHandler{svc: opts.Health}
	r.Get("/healthz", hh.ServeHTTP)
	r.Get("/api/health", hh.ServeHTTP)

	ah := &authHandler{svc: opts.Auth, cookieSecure: opts.CookieSecure}
	ch := &contactHandler{svc: opts.Contacts}
	th := &taskHandler{svc: opts.Tasks}
	lh := &leadHandler{svc: opts.Leads}
	bh := &bookingHandler{svc: opts.Booking}

	r.Route("/api", func(api chi.Router) {
		api.Post("/auth/login", ah.Login)
		api.Post("/auth/logout", ah.Logout)

		api.Group(func(authed chi.Router) {
			authed.Use(AuthMiddleware(opts.Auth))

			authed.Get("/auth/me", ah.Me)

			authed.With(RequireRoles(
				service.RoleClinicOperator,
				service.RoleClinicAdmin,
				service.RoleTopMDSupport,
			)).Group(func(cr chi.Router) {
				cr.Get("/contacts", ch.List)
				cr.Get("/contacts/{id}", ch.Get)
			})

			authed.With(RequireRoles(service.RoleTopMDSupport)).
				Post("/contacts/{id}/reveal", ch.Reveal)

			authed.With(RequireRoles(
				service.RoleClinicOperator,
				service.RoleClinicAdmin,
				service.RoleTopMDTeam,
			)).Group(func(tr chi.Router) {
				tr.Get("/tasks", th.List)
				tr.Get("/tasks/{id}", th.Get)
			})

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
				lr.Post("/leads/{id}/book", bh.BookLead)

				lr.Get("/1c/catalog", bh.Catalog)
				lr.Get("/1c/slots", bh.Slots)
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
			fs.ServeHTTP(w, r)
			return
		}
		http.ServeFile(w, r, indexPath)
	}
}
