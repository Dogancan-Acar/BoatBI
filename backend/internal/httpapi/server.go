package httpapi

import (
	"context"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"tekneturu/backend/internal/ai"
	"tekneturu/backend/internal/apperr"
	"tekneturu/backend/internal/auth"
	"tekneturu/backend/internal/config"
	"tekneturu/backend/internal/dates"
	"tekneturu/backend/internal/domain"
	"tekneturu/backend/internal/ratelimit"
	"tekneturu/backend/internal/store"
)

type server struct {
	db            *store.Store
	clock         *dates.Clock
	reports       *ai.Service
	sessions      *auth.Manager
	logins        *ratelimit.Limiter
	bookings      *ratelimit.Limiter
	publicBaseURL string
	proxyNets     []*net.IPNet
}

func New(cfg config.Config, db *store.Store, clock *dates.Clock) (http.Handler, error) {
	var model ai.LLM
	if cfg.GeminiConfigured() {
		model = ai.NewGemini(cfg.GeminiAPIKey, cfg.GeminiModel, cfg.GeminiBaseURL, cfg.GeminiTimeout)
	}
	s := &server{
		db: db, clock: clock, reports: ai.NewService(db, model, cfg.GeminiModel, cfg.AIDailyLimit),
		sessions: auth.NewManager(cfg.SessionSecret, cfg.AdminUsername, cfg.AdminPassword, cfg.CookieSecure),
		logins:   ratelimit.New(8, time.Minute), bookings: ratelimit.New(30, time.Minute),
		publicBaseURL: cfg.PublicBaseURL,
	}
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	if err := r.SetTrustedProxies(cfg.TrustedProxies); err != nil {
		return nil, err
	}
	// Gin, IP adresi veya CIDR biçimindeki proxy ayarlarını yukarıda doğrular.
	for _, proxy := range cfg.TrustedProxies {
		if ip := net.ParseIP(proxy); ip != nil {
			proxy = ip.String() + "/128"
			if ip.To4() != nil {
				proxy = ip.String() + "/32"
			}
		}
		_, network, _ := net.ParseCIDR(proxy)
		s.proxyNets = append(s.proxyNets, network)
	}
	r.Use(gin.CustomRecoveryWithWriter(io.Discard, func(c *gin.Context, _ any) { writeAppErr(c, apperr.Internal()) }))
	r.Use(func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, bodyLimit(c))
		c.Next()
	})
	r.Use(originGuard(cfg, s.proxyNets))
	r.NoRoute(func(c *gin.Context) { writeAppErr(c, apperr.NotFound("")) })
	health := func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()
		if db.Ping(ctx) != nil {
			writeAppErr(c, apperr.New(503, "unavailable", "Veritabanı hazır değil.", nil))
			return
		}
		writeData(c, 200, gin.H{"ok": true})
	}
	r.GET("/healthz", health)
	api := r.Group("/api/v1")
	api.GET("/healthz", health)
	api.GET("/public/boats/:slug", wrap(s.publicBoat))
	api.GET("/public/boats/:slug/trips", wrap(s.publicTrips))
	api.POST("/public/reservations", wrap(s.publicReservation))
	api.POST("/admin/login", wrap(s.login))
	api.POST("/admin/logout", func(c *gin.Context) {
		http.SetCookie(c.Writer, s.sessions.ClearCookie())
		writeData(c, 200, gin.H{"ok": true})
	})
	admin := api.Group("/admin", s.authorize)
	admin.GET("/me", wrap(s.me))
	admin.GET("/boats", wrap(s.listBoats))
	admin.POST("/boats", wrap(s.createBoat))
	admin.GET("/trips", wrap(s.listTrips))
	admin.POST("/trips", wrap(s.createTrip))
	admin.PATCH("/trips/:id", wrap(s.updateTrip))
	admin.GET("/campaigns", wrap(s.listCampaigns))
	admin.POST("/campaigns", wrap(s.createCampaign))
	admin.GET("/reservations", wrap(s.listReservations))
	admin.POST("/reservations", wrap(s.manualReservation))
	admin.PATCH("/reservations/:id", wrap(s.updateReservation))
	admin.GET("/analytics/overview", wrap(s.overview))
	admin.GET("/analytics/forecast", wrap(s.forecast))
	admin.POST("/ai/reports", wrap(s.generateReport))
	admin.GET("/ai/reports/latest", wrap(s.latestReport))
	admin.GET("/export/trips.csv", wrap(s.exportTrips))
	admin.POST("/boats/:id/import", wrap(s.importTrips))
	admin.GET("/import/template.csv", wrap(s.importTemplate))
	return r, nil
}
func (s *server) authorize(c *gin.Context) {
	token, _ := c.Cookie(auth.CookieName)
	session, err := s.sessions.Decode(token)
	if err != nil {
		writeAppErr(c, apperr.Unauthorized())
		return
	}
	c.Set("session", session)
	c.Next()
}
func operator(c *gin.Context) uuid.UUID { return c.MustGet("session").(auth.Session).OperatorID }
func identity(c *gin.Context, user string, op domain.Operator) {
	writeData(c, 200, gin.H{"username": user, "operator": gin.H{"id": op.ID, "name": op.Name}})
}
func (s *server) me(c *gin.Context) error {
	op, err := s.db.Operator(c.Request.Context(), operator(c))
	if err != nil {
		return err
	}
	identity(c, c.MustGet("session").(auth.Session).Username, op)
	return nil
}
func (s *server) login(c *gin.Context) error {
	key := c.ClientIP()
	if !s.logins.Allow(key) {
		return apperr.RateLimited()
	}
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := bindJSON(c, &in); err != nil {
		return err
	}
	// Her denemede bir hesap sorgusu ve bir bcrypt karşılaştırması yapılır (hesap yoksa sahte
	// hash ile); yanıt süresi kullanıcı adının varlığını ele vermez.
	user, found, err := s.db.AdminUserByUsername(c.Request.Context(), in.Username)
	if err != nil {
		return err
	}
	hash := ""
	if found {
		hash = user.PasswordHash
	}
	passwordOK := auth.VerifyPassword(hash, in.Password)
	var operatorID uuid.UUID
	switch {
	case s.sessions.CheckCredentials(in.Username, in.Password):
		// Ortam değişkenindeki demo admin her zaman varsayılan işletmeye bağlanır.
		operatorID = store.DefaultOperatorID
	case found && passwordOK && !s.sessions.IsConfiguredUsername(in.Username):
		operatorID = user.OperatorID
	default:
		return apperr.New(401, "unauthorized", "Kullanıcı adı veya parola hatalı.", nil)
	}
	op, err := s.db.Operator(c.Request.Context(), operatorID)
	if err != nil {
		return err
	}
	token, err := s.sessions.Encode(s.sessions.NewSession(in.Username, op.ID))
	if err != nil {
		return err
	}
	s.logins.Reset(key)
	http.SetCookie(c.Writer, s.sessions.Cookie(token))
	identity(c, in.Username, op)
	return nil
}
