package api

import (
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/Benderilo/GO_Frol_SERV/internal/config"
	"github.com/Benderilo/GO_Frol_SERV/internal/maxbot"
	"github.com/Benderilo/GO_Frol_SERV/internal/media"
	"github.com/Benderilo/GO_Frol_SERV/internal/pdf"
	"github.com/Benderilo/GO_Frol_SERV/internal/store"
	"github.com/Benderilo/GO_Frol_SERV/internal/web"
)

// API собирает зависимости HTTP-слоя.
type API struct {
	cfg     *config.Config
	store   *store.Store
	version string
	tmpl    *template.Template
	static  http.Handler
	favicon []byte
	media   *media.Storage
	limiter *rateLimiter
	stop    chan struct{}
	maxBot     *maxbot.Service // nil — бот в MAX не настроен
	pdf        *pdf.Renderer   // nil — печатать в PDF нечем
	staffCodes *staffCodeStore
	errors     *errorLog
}

func New(cfg *config.Config, st *store.Store, version string) (*API, error) {
	tmpl, err := web.Templates(version)
	if err != nil {
		return nil, err
	}
	staticFS, err := web.Static()
	if err != nil {
		return nil, err
	}
	// Браузеры запрашивают /favicon.ico сами, без link-тега — читаем один раз.
	favicon, err := fs.ReadFile(staticFS, "favicon.ico")
	if err != nil {
		return nil, fmt.Errorf("встроенный favicon.ico: %w", err)
	}
	storage, err := media.NewStorage(cfg.UploadsDir)
	if err != nil {
		return nil, err
	}

	a := &API{
		cfg:     cfg,
		store:   st,
		version: version,
		tmpl:    tmpl,
		static:  cacheForever(http.StripPrefix("/static/", http.FileServer(http.FS(staticFS)))),
		favicon: favicon,
		media:   storage,
		limiter: newRateLimiter(20, time.Minute),
		stop:       make(chan struct{}),
		pdf:        pdf.New(cfg.Chrome),
		staffCodes: newStaffCodeStore(),
		errors:     newErrorLog(),
	}
	go a.limiter.cleanup(5*time.Minute, a.stop)
	return a, nil
}

// SetMaxBot подключает бота MAX: приём событий и уведомления клиентов.
func (a *API) SetMaxBot(bot *maxbot.Service) {
	a.maxBot = bot
	if bot != nil {
		// Коды входа сотрудников выдаёт приложение через HTTP — бот берёт их отсюда.
		bot.SetStaffResolver(a)
	}
	// Акт сверки по запросу клиента собирает API: бот не верстает документы.
	if bot != nil && a.pdf != nil {
		bot.SetReconciler(a.makeReconciliation)
	}
}

// Close останавливает фоновые задачи HTTP-слоя.
func (a *API) Close() { close(a.stop) }

// Handler строит дерево маршрутов.
func (a *API) Handler() http.Handler {
	admin := http.NewServeMux()
	admin.HandleFunc("GET /api/v1/admin/stats", a.handleStats)
	admin.HandleFunc("GET /api/v1/admin/analytics", a.handleAnalytics)

	admin.HandleFunc("GET /api/v1/admin/orders/{id}/documents/{kind}", a.handleOrderDocument)

	admin.HandleFunc("GET /api/v1/admin/documents", a.handleListDocuments)
	admin.HandleFunc("POST /api/v1/admin/documents", a.handleCreateDocument)
	admin.HandleFunc("GET /api/v1/admin/documents/{id}", a.handleGetDocument)
	admin.HandleFunc("PATCH /api/v1/admin/documents/{id}", a.handleUpdateDocument)
	admin.HandleFunc("GET /api/v1/admin/documents/{id}/print", a.handlePrintDocument)
	admin.HandleFunc("POST /api/v1/admin/documents/{id}/issue", a.handleIssueDocument)
	admin.HandleFunc("POST /api/v1/admin/documents/{id}/annul", a.handleAnnulDocument)
	admin.HandleFunc("POST /api/v1/admin/documents/{id}/order", a.handleDocumentToOrder)
	admin.HandleFunc("DELETE /api/v1/admin/documents/{id}", a.handleDeleteDocument)
	admin.HandleFunc("POST /api/v1/admin/documents/{id}/send-max", a.handleSendDocumentMax)
	admin.HandleFunc("GET /api/v1/admin/documents/{id}/pdf", a.handleDocumentPDF)
	admin.HandleFunc("GET /api/v1/admin/clients/{id}/balance", a.handleClientBalance)

	admin.HandleFunc("GET /api/v1/admin/orders/{id}/items", a.handleListOrderItems)
	admin.HandleFunc("POST /api/v1/admin/orders/{id}/items", a.handleAddOrderItem)
	admin.HandleFunc("PUT /api/v1/admin/order-items/{id}", a.handleUpdateOrderItem)
	admin.HandleFunc("DELETE /api/v1/admin/order-items/{id}", a.handleDeleteOrderItem)
	admin.HandleFunc("POST /api/v1/admin/orders/{id}/writeoff", a.handleWriteOffOrder)

	admin.HandleFunc("GET /api/v1/admin/cash", a.handleListCash)
	admin.HandleFunc("POST /api/v1/admin/cash", a.handleAddCash)
	admin.HandleFunc("POST /api/v1/admin/cash/transfer", a.handleTransferCash)
	admin.HandleFunc("DELETE /api/v1/admin/cash/{id}", a.handleDeleteCash)
	admin.HandleFunc("GET /api/v1/admin/accounts", a.handleAccounts)
	admin.HandleFunc("GET /api/v1/admin/report", a.handleReport)
	admin.HandleFunc("GET /api/v1/admin/report/export", a.handleReportExport)

	admin.HandleFunc("GET /api/v1/admin/reports", a.handleListReports)
	admin.HandleFunc("GET /api/v1/admin/reports/{id}/run", a.handleRunReport)
	admin.HandleFunc("GET /api/v1/admin/reports/{id}/export", a.handleExportReport)

	admin.HandleFunc("GET /api/v1/admin/catalog", a.handleListCatalog)
	admin.HandleFunc("POST /api/v1/admin/catalog", a.handleCreateCatalogItem)
	admin.HandleFunc("PUT /api/v1/admin/catalog/{id}", a.handleUpdateCatalogItem)
	admin.HandleFunc("DELETE /api/v1/admin/catalog/{id}", a.handleDeleteCatalogItem)
	admin.HandleFunc("GET /api/v1/admin/stock", a.handleListStockMoves)
	admin.HandleFunc("POST /api/v1/admin/catalog/{id}/stock", a.handleAddStockMove)
	admin.HandleFunc("DELETE /api/v1/admin/stock/{id}", a.handleDeleteStockMove)

	admin.HandleFunc("GET /api/v1/admin/company", a.handleGetCompany)
	admin.HandleFunc("PUT /api/v1/admin/company", a.handleSaveCompany)

	admin.HandleFunc("PUT /api/v1/admin/site", a.handleSaveSite)
	admin.HandleFunc("POST /api/v1/admin/site/reset", a.handleResetSite)
	admin.HandleFunc("GET /api/v1/admin/app/latest", a.handleAppLatest)
	admin.HandleFunc("GET /api/v1/admin/app/apk", a.handleAppApk)

	// Объекты (адреса), уведомления сотрудникам, QR по реквизитам,
	// настройки бота и журнал ошибок.
	admin.HandleFunc("GET /api/v1/admin/objects", a.handleListObjects)
	admin.HandleFunc("POST /api/v1/admin/objects", a.handleCreateObject)
	admin.HandleFunc("GET /api/v1/admin/objects/{id}", a.handleGetObject)
	admin.HandleFunc("PUT /api/v1/admin/objects/{id}", a.handleUpdateObject)
	admin.HandleFunc("DELETE /api/v1/admin/objects/{id}", a.handleDeleteObject)
	admin.HandleFunc("GET /api/v1/admin/objects/{id}/payments", a.handleObjectPayments)
	admin.HandleFunc("GET /api/v1/admin/objects/{id}/workers", a.handleObjectWorkers)
	admin.HandleFunc("POST /api/v1/admin/objects/{id}/workers", a.handleAddObjectWorker)
	admin.HandleFunc("DELETE /api/v1/admin/objects/{id}/workers/{workerId}", a.handleRemoveObjectWorker)

	admin.HandleFunc("GET /api/v1/admin/notify", a.handleNotifyStatus)
	admin.HandleFunc("POST /api/v1/admin/notify/code", a.handleIssueStaffCode)
	admin.HandleFunc("PATCH /api/v1/admin/notify/{id}", a.handleUpdateRecipient)
	admin.HandleFunc("DELETE /api/v1/admin/notify/{id}", a.handleDeleteRecipient)

	admin.HandleFunc("/api/v1/admin/company/qr", a.handleCompanyQR)
	admin.HandleFunc("/api/v1/admin/bot", a.handleBot)
	admin.HandleFunc("/api/v1/admin/bot/ai-test", a.handleBotAITest)
	admin.HandleFunc("/api/v1/admin/errors", a.handleErrors)

	admin.HandleFunc("GET /api/v1/admin/site/works", a.handleListSiteWorks)
	admin.HandleFunc("POST /api/v1/admin/site/works", a.handleUploadSiteWork)
	admin.HandleFunc("PATCH /api/v1/admin/site/works/{id}", a.handleUpdateSiteWork)
	admin.HandleFunc("POST /api/v1/admin/site/works/{id}/move", a.handleMoveSiteWork)
	admin.HandleFunc("DELETE /api/v1/admin/site/works/{id}", a.handleDeleteSiteWork)

	admin.HandleFunc("GET /api/v1/admin/clients", a.handleListClients)
	admin.HandleFunc("POST /api/v1/admin/clients", a.handleCreateClient)
	admin.HandleFunc("GET /api/v1/admin/clients/{id}", a.handleGetClient)
	admin.HandleFunc("PUT /api/v1/admin/clients/{id}", a.handleUpdateClient)
	admin.HandleFunc("DELETE /api/v1/admin/clients/{id}", a.handleDeleteClient)

	admin.HandleFunc("GET /api/v1/admin/orders", a.handleListOrders)
	admin.HandleFunc("POST /api/v1/admin/orders", a.handleCreateOrder)
	admin.HandleFunc("GET /api/v1/admin/orders/{id}", a.handleGetOrder)
	admin.HandleFunc("PUT /api/v1/admin/orders/{id}", a.handleUpdateOrder)
	admin.HandleFunc("DELETE /api/v1/admin/orders/{id}", a.handleDeleteOrder)

	admin.HandleFunc("GET /api/v1/admin/clients/{id}/orders", a.handleClientOrders)
	admin.HandleFunc("POST /api/v1/admin/clients/{id}/access", a.handleGrantAccess)
	admin.HandleFunc("DELETE /api/v1/admin/clients/{id}/access", a.handleRevokeAccess)

	admin.HandleFunc("GET /api/v1/admin/orders/{id}/photos", a.handleListPhotos)
	admin.HandleFunc("POST /api/v1/admin/orders/{id}/photos", a.handleUploadPhoto)
	admin.HandleFunc("PATCH /api/v1/admin/photos/{id}", a.handleUpdatePhoto)
	admin.HandleFunc("DELETE /api/v1/admin/photos/{id}", a.handleDeletePhoto)

	admin.HandleFunc("GET /api/v1/admin/orders/{id}/payments", a.handleListPayments)
	admin.HandleFunc("POST /api/v1/admin/orders/{id}/payments", a.handleCreatePayment)
	admin.HandleFunc("DELETE /api/v1/admin/payments/{id}", a.handleDeletePayment)

	admin.HandleFunc("GET /api/v1/admin/requests", a.handleListRequests)
	admin.HandleFunc("PATCH /api/v1/admin/requests/{id}", a.handleUpdateRequest)
	admin.HandleFunc("POST /api/v1/admin/requests/{id}/order", a.handleOrderFromRequest)
	admin.HandleFunc("DELETE /api/v1/admin/requests/{id}", a.handleDeleteRequest)

	admin.HandleFunc("GET /api/v1/admin/export.xlsx", a.handleExport)
	admin.HandleFunc("POST /api/v1/admin/import", a.handleImport)

	admin.HandleFunc("GET /api/v1/admin/tasks", a.handleListTasks)
	admin.HandleFunc("POST /api/v1/admin/tasks", a.handleCreateTask)
	admin.HandleFunc("PUT /api/v1/admin/tasks/{id}", a.handleUpdateTask)
	admin.HandleFunc("PATCH /api/v1/admin/tasks/{id}", a.handleSetTaskDone)
	admin.HandleFunc("DELETE /api/v1/admin/tasks/{id}", a.handleDeleteTask)

	admin.HandleFunc("GET /api/v1/admin/workers", a.handleListWorkers)
	admin.HandleFunc("POST /api/v1/admin/workers", a.handleCreateWorker)
	admin.HandleFunc("GET /api/v1/admin/workers/{id}", a.handleGetWorker)
	admin.HandleFunc("PUT /api/v1/admin/workers/{id}", a.handleUpdateWorker)
	admin.HandleFunc("DELETE /api/v1/admin/workers/{id}", a.handleDeleteWorker)
	admin.HandleFunc("GET /api/v1/admin/workdays", a.handleListWorkDays)
	admin.HandleFunc("PUT /api/v1/admin/workers/{id}/days/{date}", a.handleSetWorkDay)
	admin.HandleFunc("DELETE /api/v1/admin/workers/{id}/days/{date}", a.handleRemoveWorkDay)
	admin.HandleFunc("POST /api/v1/admin/workers/{id}/payout", a.handlePayoutWorker)

	admin.HandleFunc("GET /api/v1/admin/payroll", a.handlePayroll)
	admin.HandleFunc("PUT /api/v1/admin/payroll/settings", a.handleSavePayrollSettings)
	admin.HandleFunc("PUT /api/v1/admin/payroll/dates/{month}", a.handleSetPayrollDates)
	admin.HandleFunc("POST /api/v1/admin/payroll/payments", a.handleAddSalaryPayment)
	admin.HandleFunc("PUT /api/v1/admin/payroll/payments/{id}", a.handleUpdateSalaryPayment)
	admin.HandleFunc("DELETE /api/v1/admin/payroll/payments/{id}", a.handleDeleteSalaryPayment)

	admin.HandleFunc("GET /api/v1/admin/backup", a.handleDownloadBackup)

	admin.HandleFunc("GET /api/v1/admin/files", a.handleListFiles)
	admin.HandleFunc("POST /api/v1/admin/files", a.handleUploadFile)
	admin.HandleFunc("GET /api/v1/admin/files/{id}/raw", a.handleDownloadFile)
	admin.HandleFunc("PUT /api/v1/admin/files/{id}", a.handleRenameFile)
	admin.HandleFunc("DELETE /api/v1/admin/files/{id}", a.handleDeleteFile)
	admin.HandleFunc("POST /api/v1/admin/folders", a.handleCreateFolder)
	admin.HandleFunc("PUT /api/v1/admin/folders/{id}", a.handleRenameFolder)
	admin.HandleFunc("DELETE /api/v1/admin/folders/{id}", a.handleDeleteFolder)

	admin.HandleFunc("GET /api/v1/admin/audit", a.handleListAudit)
	admin.HandleFunc("GET /api/v1/admin/clients/duplicates", a.handleFindDuplicates)
	admin.HandleFunc("POST /api/v1/admin/clients/merge", a.handleMergeClients)

	admin.HandleFunc("GET /api/v1/auth/me", a.handleMe)
	admin.HandleFunc("POST /api/v1/auth/password", a.handleChangePassword)

	mux := http.NewServeMux()

	// Публичная часть.
	mux.HandleFunc("GET /{$}", a.handleLanding)
	mux.HandleFunc("GET /robots.txt", a.handleRobots)
	mux.HandleFunc("GET /sitemap.xml", a.handleSitemap)
	mux.Handle("GET /static/", a.static)
	mux.HandleFunc("GET /favicon.ico", a.handleFavicon)
	mux.HandleFunc("GET /api/v1/health", a.handleHealth)
	mux.HandleFunc("GET /api/v1/site", a.handleGetSite)
	mux.HandleFunc("GET /cabinet", a.handleCabinet)
	mux.HandleFunc("GET /media/{token}", a.handleMedia)
	mux.HandleFunc("GET /media/{token}/thumb", a.handleMedia)
	mux.HandleFunc("GET /works/{token}", a.handleWorkMedia)
	mux.HandleFunc("GET /works/{token}/thumb", a.handleWorkMedia)
	mux.Handle("POST /api/v1/portal/login", a.limiter.middleware(http.HandlerFunc(a.handlePortalLogin)))
	mux.HandleFunc("POST /api/v1/portal/logout", a.handlePortalLogout)
	mux.HandleFunc("GET /api/v1/portal/me", a.handlePortalMe)
	mux.Handle("POST /api/v1/requests", a.limiter.middleware(http.HandlerFunc(a.handleCreateRequest)))
	mux.HandleFunc("POST "+maxbot.WebhookPath, a.handleMaxWebhook)
	mux.Handle("POST /api/v1/auth/login", a.limiter.middleware(http.HandlerFunc(a.handleLogin)))

	// Веб-панель: адрес нигде не опубликован, вход — теми же логином и паролем.
	mux.HandleFunc("GET "+AdminPath, a.handleAdminPage)
	mux.HandleFunc("GET "+AdminPath+"/{$}", a.handleAdminPage)
	mux.Handle("POST /api/v1/auth/web-login", a.limiter.middleware(http.HandlerFunc(a.handleWebLogin)))
	mux.HandleFunc("POST /api/v1/auth/web-logout", a.handleWebLogout)

	// Защищённая часть — единый префикс, один слой авторизации.
	mux.Handle("/api/v1/admin/", a.requireAuth(admin))
	mux.Handle("GET /api/v1/auth/me", a.requireAuth(admin))
	mux.Handle("POST /api/v1/auth/password", a.requireAuth(admin))

	mux.HandleFunc("/", a.handleNotFound)

	return withRecover(withLogging(withSecurityHeaders(withCORS(a.cfg.AllowedOrigins, mux))))
}

// cacheForever разрешает долгий кеш: ссылки на статику версионированы,
// поэтому после обновления сервера браузер запросит новый адрес.
func cacheForever(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/static/admin/"):
			// Модули панели подгружают друг друга без метки версии —
			// после обновления сервера браузер обязан их перепроверить.
			w.Header().Set("Cache-Control", "no-cache")
		case r.URL.Query().Get("v") != "":
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		default:
			w.Header().Set("Cache-Control", "public, max-age=300")
		}
		next.ServeHTTP(w, r)
	})
}

// handleMaxWebhook принимает события бота; подпись проверяет сам бот.
func (a *API) handleMaxWebhook(w http.ResponseWriter, r *http.Request) {
	if a.maxBot == nil {
		a.handleNotFound(w, r)
		return
	}
	a.maxBot.ServeHTTP(w, r)
}

func (a *API) handleNotFound(w http.ResponseWriter, r *http.Request) {
	writeError(w, http.StatusNotFound, "not_found", "Страница или метод не найдены")
}

// handleFavicon отдаёт встроенную иконку сайта.
func (a *API) handleFavicon(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "image/x-icon")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write(a.favicon)
}

// handleCabinet отдаёт страницу личного кабинета клиента.
// Данные страница подгружает сама через /api/v1/portal/me.
func (a *API) handleCabinet(w http.ResponseWriter, r *http.Request) {
	content, err := a.store.SiteContent(r.Context())
	if err != nil {
		writeStoreError(w, err)
		return
	}
	content.Contacts = normalizeContacts(content.Contacts)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	if err := a.tmpl.ExecuteTemplate(w, "cabinet.html", content); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось отрисовать страницу")
	}
}

// normalizeContacts срезает случайные пробелы по краям контактов:
// они иначе попадают в mailto:, tel: и разметку schema.org.
func normalizeContacts(c store.Contacts) store.Contacts {
	c.Phone = strings.TrimSpace(c.Phone)
	c.Email = strings.TrimSpace(c.Email)
	c.Address = strings.TrimSpace(c.Address)
	c.City = strings.TrimSpace(c.City)
	c.Telegram = strings.TrimSpace(c.Telegram)
	c.WhatsApp = strings.TrimSpace(c.WhatsApp)
	c.Max = strings.TrimSpace(c.Max)
	c.WorkHours = strings.TrimSpace(c.WorkHours)
	c.WorkHoursSchema = strings.TrimSpace(c.WorkHoursSchema)
	return c
}

// landingData оборачивает содержимое сайта SEO-параметрами: каноническим
// адресом и городом. Встраивание сохраняет старые обращения шаблона .Hero,
// .Services и т.д.
type landingData struct {
	store.SiteContent
	WorkPhotos []store.SiteWork // пусто или раздел выключен — карусели на странице нет
	Canonical string
	City      string
	Region    string
}

// handleLanding рендерит публичную страницу актуальным содержимым из БД.
func (a *API) handleLanding(w http.ResponseWriter, r *http.Request) {
	content, err := a.store.SiteContent(r.Context())
	if err != nil {
		writeStoreError(w, err)
		return
	}
	data := landingData{
		SiteContent: content,
		Canonical:   a.siteBaseURL(),
		City:        content.Contacts.City,
		Region:      "Саратовская область",
	}
	// Сайт мог быть сохранён до появления поля «Город» — подставляем разумное.
	if data.City == "" {
		data.City = "Балаково"
	}
	data.Contacts = normalizeContacts(data.Contacts)
	if content.Works.Enabled {
		works, err := a.store.SiteWorks(r.Context())
		if err != nil {
			// Без карусели страница всё равно полезна — не роняем её.
			slog.Error("снимки работ для витрины", "err", err)
		}
		data.WorkPhotos = withWorkURLs(works)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	if err := a.tmpl.ExecuteTemplate(w, "index.html", data); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось отрисовать страницу")
	}
}

// siteBaseURL — канонический адрес сайта для SEO-служебных файлов.
// Пустой, если домен ещё не настроен: тогда canonical просто не печатаем.
func (a *API) siteBaseURL() string {
	if len(a.cfg.Domains) == 0 {
		return ""
	}
	return "https://" + a.cfg.Domains[0]
}

// handleRobots разрешает индексацию всего, кроме кабинета клиента.
func (a *API) handleRobots(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	sb := strings.Builder{}
	sb.WriteString("User-agent: *\nAllow: /\nDisallow: /cabinet\nDisallow: /api/\n")
	if base := a.siteBaseURL(); base != "" {
		sb.WriteString("Sitemap: " + base + "/sitemap.xml\n")
	}
	_, _ = w.Write([]byte(sb.String()))
}

// handleSitemap — минимальная карта: лендинг одной страницей.
func (a *API) handleSitemap(w http.ResponseWriter, r *http.Request) {
	base := a.siteBaseURL()
	if base == "" {
		writeError(w, http.StatusNotFound, "not_found", "Домен не настроен")
		return
	}
	content, err := a.store.SiteContent(r.Context())
	if err != nil {
		writeStoreError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	lastmod := content.UpdatedAt
	if len(lastmod) > 10 {
		lastmod = lastmod[:10] // YYYY-MM-DD из RFC3339
	}
	fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
  <url>
    <loc>%s/</loc>
    <lastmod>%s</lastmod>
    <changefreq>weekly</changefreq>
    <priority>1.0</priority>
  </url>
</urlset>`, base, lastmod)
}
