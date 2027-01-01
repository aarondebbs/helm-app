// Package server implements the Helm web server: admin API, agent hub and UI.
package server

import (
	"embed"
	"encoding/json"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

//go:embed web
var webFS embed.FS

func init() { _ = mime.AddExtensionType(".woff2", "font/woff2") }

// Config controls the server.
type Config struct {
	DataDir     string
	Listen      string // e.g. 127.0.0.1:8787
	Dev         bool   // allow insecure cookies (plain HTTP on localhost)
	TrustProxy  bool   // trust X-Forwarded-For from a loopback proxy (Tailscale Funnel)
	DefaultRepo string // GitHub owner/name used for updates until one is saved in the portal
	RDPBind     string // address the RDP tunnel listeners bind to (default 127.0.0.1)
	Version     string
	// UpdatePubKey is the hex ed25519 release key (compiled in); GitHubAPI overrides the API base in tests.
	UpdatePubKey string
	GitHubAPI    string
	// GoogleTokenURL overrides Google's token endpoint in tests.
	GoogleTokenURL string
}

// Server is the Helm server.
type Server struct {
	cfg        Config
	st         *Store
	db         *DB
	cve        *cveEngine
	hist       *histStore
	stop       chan struct{}
	wg         sync.WaitGroup
	sess       *sessions
	hub        *Hub
	oidc       oidcStore
	upd        *updater
	looks      focusLooks // see focus.go
	byHand     sync.Map   // device id -> when someone pressed Update agent now (rollout.go)
	pushed     sync.Map   // device id -> agent version it was told to get
	loginIP    *limiter
	loginAcct  *limiter
	agentIP    *limiter
	audit      *auditLog
	tunnels    *tunnelMgr
	short      shortRoute // see shortroute.go
	tasks      *taskBook
	fixes      fixBook
	log        *log.Logger
	handler    http.Handler
	alarm      alarmState
	chal       *challenges  // for passkeys
	watchMu    sync.Mutex   // one round of checks of watched devices at a time
	vault      *vault       // recovery keys of the PCs' disks
	diskChecks sync.Map     // "deviceID|request" -> chan string: a Mac's answer about a typed key
	copyMu     sync.Mutex   // one round of backup copies at a time
	upSince    atomic.Value // time.Time the background work started; PCs need a moment to reconnect after that
}

// New creates a server.
func New(cfg Config) (*Server, error) {
	repaired, err := repairData(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	st, err := OpenStore(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	if cfg.RDPBind == "" {
		cfg.RDPBind = "127.0.0.1"
	}
	db, err := OpenDB(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	// Every Helm install updates from the same public repository, so it is never asked for.
	repo := cfg.DefaultRepo
	if repo == "" || !reRepo.MatchString(repo) {
		repo = officialRepo
	}
	if db.settings().UpdateRepo == "" {
		db.update(func(d *dbData) { d.Settings.UpdateRepo = repo })
	}
	keys, keyNotice, err := openVault(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	if keyNotice != nil {
		repaired = append(repaired, *keyNotice)
	}
	s := &Server{
		vault:     keys,
		cfg:       cfg,
		st:        st,
		db:        db,
		hist:      newHistStore(),
		stop:      make(chan struct{}),
		sess:      newSessions(),
		chal:      newChallenges(),
		hub:       newHub(),
		loginIP:   newLimiter(5, 15*time.Minute, 15*time.Minute),
		loginAcct: newLimiter(30, time.Hour, 15*time.Minute),
		agentIP:   newLimiter(30, 10*time.Minute, 10*time.Minute),
		audit:     newAudit(filepath.Join(cfg.DataDir, "audit.jsonl")),
		log:       log.New(os.Stderr, "helm: ", log.LstdFlags),
	}
	for _, n := range repaired {
		s.log.Printf("%s: %s", n.Title, n.Detail)
		s.audit.add(AuditEntry{IP: "server", Action: "data_repaired", Detail: n.Detail})
		db.update(func(d *dbData) { d.addNotice(n.Severity, n.Title, n.Detail) })
	}
	s.readUndone()
	s.ensurePlans()
	s.cve = newCVEEngine(cfg.DataDir, func() string { return s.db.settings().NVDKey })
	s.tunnels = newTunnelMgr(s)
	s.tasks = newTaskBook()
	s.hub.onFinish = func(j Job) { s.storeInventory(j); s.storeAV(j); s.notePower(j); s.storeHealth(j) }
	s.hookTasks()
	s.upd = newUpdater(cfg)
	s.upd.exit = func() { s.Close(); os.Exit(0) }
	s.handler = s.routes()
	return s, nil
}

// Handler returns the HTTP handler (for tests and embedding).
func (s *Server) Handler() http.Handler { return s.handler }

// Store exposes the store for CLI commands.
func (s *Server) Store() *Store { return s.st }

// StartBackground launches the alert engine, scheduler and CVE downloader.
func (s *Server) StartBackground() {
	s.upSince.Store(time.Now())
	s.cve.start()
	s.every(5*time.Minute, s.keepShortRoute)
	s.every(time.Hour, s.autoBackup)
	s.every(10*time.Minute, func() { s.copyBackups(false) })
	s.every(time.Minute, s.alarmTick)
	s.every(30*time.Second, s.runWatches)
	s.every(time.Hour, s.autoUpdateCheck)
	s.every(5*time.Minute, s.autoServerUpdate)
	s.every(time.Minute, s.rolloutTick)
	s.every(10*time.Minute, s.autoInventory)
	s.every(10*time.Minute, s.autoHealth)
	s.every(30*time.Second, s.evalAlerts)
	s.every(5*time.Second, s.chatFlush)
	s.every(time.Hour, s.chatPurge)
	s.every(15*time.Second, s.runDueSchedules)
	s.every(20*time.Second, s.runDueAppJobs)
	s.every(time.Minute, s.sampleUptime)
	s.every(5*time.Minute, s.autoScan)
	s.every(2*time.Minute, s.autoPatch)
	s.every(20*time.Minute, s.autoAV)
	s.every(10*time.Minute, s.autoFix)
	s.every(5*time.Minute, s.autoDisk)
}

// every runs fn in the background until the server closes, which waits for it.
func (s *Server) every(d time.Duration, fn func()) {
	s.wg.Add(1)
	go s.loop(d, fn)
}

func (s *Server) loop(every time.Duration, fn func()) {
	defer s.wg.Done()
	t := time.NewTicker(every)
	defer t.Stop()
	time.AfterFunc(5*time.Second, func() {
		select {
		case <-s.stop:
		default:
			fn()
		}
	})
	for {
		select {
		case <-t.C:
			fn()
		case <-s.stop:
			return
		}
	}
}

// Close flushes state and stops background work.
func (s *Server) Close() {
	select {
	case <-s.stop:
		return
	default:
		close(s.stop)
	}
	s.wg.Wait()
	s.short.close()
	s.markSeen()
	s.cve.close()
	s.db.Close()
	s.st.Close()
}

// Run serves until the listener fails.
func (s *Server) Run() error {
	srv := &http.Server{
		Addr:              s.cfg.Listen,
		Handler:           s.handler,
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       2 * time.Minute,
		ErrorLog:          s.log,
	}
	s.StartBackground()
	s.log.Printf("listening on %s (version %s)", s.cfg.Listen, s.cfg.Version)
	return srv.ListenAndServe()
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()

	// public
	mux.HandleFunc("POST /api/login", s.handleLogin)
	mux.HandleFunc("GET /api/auth/google/start", s.handleGoogleStart)
	mux.HandleFunc("GET /api/auth/google/callback", s.handleGoogleCallback)
	mux.HandleFunc("GET /api/settings/google", s.authed(s.handleGoogleGet, false))
	mux.HandleFunc("PUT /api/settings/google", s.authed(s.handleGooglePut, true))
	mux.HandleFunc("POST /api/agent/enroll", s.handleEnroll)
	mux.HandleFunc("GET /api/agent/update", s.handleAgentUpdate)
	mux.HandleFunc("GET /api/agent/macapp", s.handleAgentMacApp)
	mux.HandleFunc("GET /api/viewer/update", s.handleViewerUpdate)
	mux.HandleFunc("GET /ws/agent", s.handleAgentWS)
	mux.HandleFunc("GET /ws/agent/chan/{sid}", s.handleAgentChan)
	mux.HandleFunc("GET /dl/{file}", s.handleDownloadDist)
	mux.HandleFunc("GET /dl/releases/{dir}/{file}", s.handleDownloadRelease)

	// authenticated
	mux.HandleFunc("GET /api/me", s.authed(s.handleMe, false))
	mux.HandleFunc("GET /api/network/sources", s.authed(s.handleNetSources, false))
	mux.HandleFunc("POST /api/network/scan", s.authed(s.handleNetScan, true))
	mux.HandleFunc("POST /api/network/install", s.authed(s.handleNetInstall, true))
	mux.HandleFunc("GET /api/users", s.authed(s.handleUsers, false))
	mux.HandleFunc("POST /api/users", s.authed(s.handleUserAdd, true))
	mux.HandleFunc("POST /api/users/remove", s.authed(s.handleUserRemove, true))
	mux.HandleFunc("POST /api/users/reset", s.authed(s.handleUserReset, true))
	mux.HandleFunc("POST /api/logout", s.authed(s.handleLogout, true))
	mux.HandleFunc("POST /api/account/2fa/begin", s.authed(s.handle2faBegin, true))
	mux.HandleFunc("POST /api/account/2fa/confirm", s.authed(s.handle2faConfirm, true))
	mux.HandleFunc("POST /api/account/2fa/disable", s.authed(s.handle2faDisable, true))
	mux.HandleFunc("GET /api/auth/config", s.handleAuthConfig)
	mux.HandleFunc("PUT /api/brand", s.authed(s.handleBrandPut, true))
	mux.HandleFunc("GET /api/maker-logos", s.authed(s.handleMakerLogos, false))
	mux.HandleFunc("PUT /api/maker-logos", s.authed(s.handleMakerLogoPut, true))
	mux.HandleFunc("GET /api/update", s.authed(s.handleUpdateGet, false))
	mux.HandleFunc("GET /api/update/releases", s.authed(s.handleUpdateReleases, false))
	mux.HandleFunc("POST /api/update/check", s.authed(s.handleUpdateCheck, false))
	mux.HandleFunc("GET /api/health", s.authed(s.handleHealth, false))
	mux.HandleFunc("GET /healthz", s.handleHealthz)
	mux.HandleFunc("GET /api/activity/tasks", s.authed(s.handleTasks, false))
	mux.HandleFunc("POST /api/security/accept", s.authed(s.handleAcceptRisk, true))
	mux.HandleFunc("POST /api/security/unaccept", s.authed(s.handleUnacceptRisk, true))
	mux.HandleFunc("POST /api/devices/{id}/update-software", s.authed(s.handleUpdateSoftware, true))
	mux.HandleFunc("GET /api/devices/{id}/fixes", s.authed(s.handleFixesGet, false))
	mux.HandleFunc("POST /api/devices/{id}/fixes", s.authed(s.handleFixesRun, true))
	mux.HandleFunc("GET /api/disks", s.authed(s.handleDisks, false))
	mux.HandleFunc("DELETE /api/disks/{id}", s.authed(s.handleDiskForget, true))
	mux.HandleFunc("GET /api/devices/{id}/disk", s.authed(s.handleDisk, false))
	mux.HandleFunc("POST /api/devices/{id}/disk/check", s.authed(s.handleDiskCheck, true))
	mux.HandleFunc("POST /api/devices/{id}/disk/key", s.authed(s.handleDiskKey, true))
	mux.HandleFunc("POST /api/devices/{id}/disk/adopt", s.authed(s.handleDiskAdopt, true))
	mux.HandleFunc("GET /api/plans", s.authed(s.handlePlans, false))
	mux.HandleFunc("POST /api/plans", s.authed(s.handlePlanCreate, true))
	mux.HandleFunc("PUT /api/plans/{id}", s.authed(s.handlePlanUpdate, true))
	mux.HandleFunc("DELETE /api/plans/{id}", s.authed(s.handlePlanDelete, true))
	mux.HandleFunc("GET /api/devices/{id}/plan", s.authed(s.handleDevicePlanGet, false))
	mux.HandleFunc("POST /api/devices/{id}/plan", s.authed(s.handleDevicePlan, true))
	mux.HandleFunc("GET /api/devices/{id}/control", s.authed(s.handleControlGet, false))
	mux.HandleFunc("POST /api/devices/{id}/control/unlock", s.authed(s.handleUSBUnlock, true))
	mux.HandleFunc("POST /api/devices/{id}/control/drives", s.authed(s.handleDriveApprove, true))
	mux.HandleFunc("DELETE /api/devices/{id}/control/drives", s.authed(s.handleDriveRevoke, true))
	mux.HandleFunc("GET /api/patch-window", s.authed(s.handlePatchGet, false))
	mux.HandleFunc("PUT /api/patch-window", s.authed(s.handlePatchPut, true))
	mux.HandleFunc("GET /api/push/key", s.authed(s.handlePushKey, false))
	mux.HandleFunc("GET /api/push/status", s.authed(s.handlePushStatus, false))
	mux.HandleFunc("POST /api/push/subscribe", s.authed(s.handlePushSubscribe, true))
	mux.HandleFunc("POST /api/push/unsubscribe", s.authed(s.handlePushUnsubscribe, true))
	mux.HandleFunc("POST /api/push/test", s.authed(s.handlePushTest, true))
	mux.HandleFunc("GET /api/server-update-window", s.authed(s.handleServerWindowGet, false))
	mux.HandleFunc("PUT /api/server-update-window", s.authed(s.handleServerWindowPut, true))
	mux.HandleFunc("GET /api/backups", s.authed(s.handleBackupsList, false))
	mux.HandleFunc("POST /api/backups", s.authed(s.handleBackupCreate, true))
	mux.HandleFunc("POST /api/backups/upload", s.authed(s.handleBackupUpload, true))
	mux.HandleFunc("POST /api/backups/restore", s.authed(s.handleBackupRestore, true))
	mux.HandleFunc("GET /api/backups/{name}", s.authed(s.handleBackupDownload, false))
	mux.HandleFunc("DELETE /api/backups/{name}", s.authed(s.handleBackupDelete, true))
	mux.HandleFunc("POST /api/update/agents", s.authed(s.handleUpdateAgents, true))
	mux.HandleFunc("PUT /api/update/rollout", s.authed(s.handleRolloutPut, true))
	mux.HandleFunc("POST /api/update/release", s.authed(s.handleRolloutRelease, true))
	mux.HandleFunc("POST /api/update/server", s.authed(s.handleUpdateServer, true))
	mux.HandleFunc("GET /api/devices/{id}/inventory", s.authed(s.handleDeviceInventory, false))
	mux.HandleFunc("PUT /api/account/profile", s.authed(s.handleProfileSet, true))
	mux.HandleFunc("POST /api/account/password", s.authed(s.handleChangePassword, true))
	mux.HandleFunc("POST /api/account/username", s.authed(s.handleChangeUsername, true))
	mux.HandleFunc("POST /api/passkey/challenge", s.handlePasskeyChallenge)
	mux.HandleFunc("POST /api/passkey/login", s.handlePasskeyLogin)
	mux.HandleFunc("GET /api/account/passkeys", s.authed(s.handlePasskeys, false))
	mux.HandleFunc("POST /api/account/passkeys/begin", s.authed(s.handlePasskeyBegin, true))
	mux.HandleFunc("POST /api/account/passkeys", s.authed(s.handlePasskeyAdd, true))
	mux.HandleFunc("DELETE /api/account/passkeys/{id}", s.authed(s.handlePasskeyDelete, true))
	mux.HandleFunc("POST /api/account/passkeys/stepup", s.authed(s.handlePasskeyStepUp, true))
	mux.HandleFunc("POST /api/stepup", s.authed(s.handleStepUp, true))
	mux.HandleFunc("GET /api/info", s.authed(s.handleInfo, false))
	mux.HandleFunc("GET /api/devices", s.authed(s.handleDevices, false))
	mux.HandleFunc("GET /api/devices/{id}", s.authed(s.handleDevice, false))
	mux.HandleFunc("POST /api/devices/{id}/approve", s.authed(s.handleApprove, true))
	mux.HandleFunc("GET /api/av", s.authed(s.handleAV, false))
	mux.HandleFunc("POST /api/av/update", s.authed(s.handleAVUpdateAll, true))
	mux.HandleFunc("POST /api/devices/{id}/onboard", s.authed(s.handleOnboard, true))
	mux.HandleFunc("POST /api/devices/{id}/options", s.authed(s.handleOpts, true))
	mux.HandleFunc("POST /api/devices/{id}/agent-settings", s.authed(s.handleAgentSettings, true))
	mux.HandleFunc("POST /api/devices/{id}/modules", s.authed(s.handleModules, true))
	mux.HandleFunc("POST /api/devices/{id}/edit", s.authed(s.handleEdit, true))
	mux.HandleFunc("DELETE /api/devices/{id}", s.authed(s.handleDeleteDevice, true))
	mux.HandleFunc("POST /api/devices/{id}/cmd", s.authed(s.handleCmd, true))
	mux.HandleFunc("POST /api/devices/{id}/focus", s.authed(s.handleFocus, true))
	mux.HandleFunc("POST /api/devices/{id}/wake", s.authed(s.handleWake, true))
	mux.HandleFunc("GET /api/devices/{id}/jobs", s.authed(s.handleDeviceJobs, false))
	mux.HandleFunc("GET /api/jobs/{id}", s.authed(s.handleJob, false))
	mux.HandleFunc("GET /api/tokens", s.authed(s.handleTokens, false))
	mux.HandleFunc("POST /api/tokens", s.authed(s.handleCreateToken, true))
	mux.HandleFunc("POST /api/installer", s.authed(s.handleInstaller, true))
	mux.HandleFunc("DELETE /api/tokens/{id}", s.authed(s.handleRevokeToken, true))
	mux.HandleFunc("GET /api/audit", s.authed(s.handleAudit, false))
	mux.HandleFunc("POST /api/devices/{id}/rdp/open", s.authed(s.handleRDPOpen, true))
	mux.HandleFunc("GET /api/tunnels", s.authed(s.handleTunnels, false))
	mux.HandleFunc("DELETE /api/tunnels/{id}", s.authed(s.handleTunnelClose, true))
	mux.HandleFunc("GET /api/devices/{id}/download", s.authed(s.handleFileDownload, false))
	mux.HandleFunc("POST /api/devices/{id}/upload", s.authed(s.handleFileUpload, true))
	mux.HandleFunc("GET /api/agent/package/{id}", s.handleAgentPackage)
	mux.HandleFunc("GET /api/dashboard", s.authed(s.handleDashboard, false))
	mux.HandleFunc("GET /api/devices/{id}/scan", s.authed(s.handleDeviceScan, false))
	mux.HandleFunc("POST /api/devices/{id}/scan", s.authed(s.handleDeviceScanStart, true))
	mux.HandleFunc("GET /api/devices/{id}/history", s.authed(s.handleDeviceHistory, false))
	mux.HandleFunc("GET /api/software", s.authed(s.handleSoftware, false))
	mux.HandleFunc("GET /api/security", s.authed(s.handleFleetSecurity, false))
	mux.HandleFunc("GET /api/reports/{kind}", s.authed(s.handleReport, false))
	mux.HandleFunc("GET /api/sessions", s.authed(s.handleSessions, false))
	mux.HandleFunc("GET /api/alerts", s.authed(s.handleAlerts, false))
	mux.HandleFunc("POST /api/alerts/{id}/ack", s.authed(s.handleAlertAck, true))
	mux.HandleFunc("GET /api/prefs", s.authed(s.handlePrefsGet, false))
	mux.HandleFunc("GET /api/uptime", s.authed(s.handleUptime, false))
	mux.HandleFunc("PUT /api/prefs", s.authed(s.handlePrefsPut, true))
	mux.HandleFunc("GET /api/watches", s.authed(s.handleWatches, false))
	mux.HandleFunc("POST /api/watches", s.authed(s.handleWatchSave, true))
	mux.HandleFunc("PUT /api/watches/{id}", s.authed(s.handleWatchSave, true))
	mux.HandleFunc("DELETE /api/watches/{id}", s.authed(s.handleWatchDelete, true))
	mux.HandleFunc("POST /api/watches/{id}/check", s.authed(s.handleWatchCheck, true))
	mux.HandleFunc("GET /api/alert-rules", s.authed(s.handleAlertRules, false))
	mux.HandleFunc("POST /api/alert-rules", s.authed(s.handleAlertRuleSave, true))
	mux.HandleFunc("PUT /api/alert-rules/{id}", s.authed(s.handleAlertRuleSave, true))
	mux.HandleFunc("DELETE /api/alert-rules/{id}", s.authed(s.handleAlertRuleDelete, true))
	mux.HandleFunc("POST /api/alert-rules/{id}/test", s.authed(s.handleAlertRuleTest, true))
	mux.HandleFunc("POST /api/alerts/clear", s.authed(s.handleAlertsClear, true))
	mux.HandleFunc("GET /api/settings", s.authed(s.handleSettingsGet, false))
	mux.HandleFunc("PUT /api/settings", s.authed(s.handleSettingsPut, true))
	mux.HandleFunc("POST /api/settings/telegram-test", s.authed(s.handleTelegramTest, true))
	mux.HandleFunc("GET /api/settings/outside-alarm", s.authed(s.handleAlarmGet, false))
	mux.HandleFunc("PUT /api/settings/outside-alarm", s.authed(s.handleAlarmPut, true))
	mux.HandleFunc("GET /api/settings/quiet", s.authed(s.handleQuietGet, false))
	mux.HandleFunc("PUT /api/settings/quiet", s.authed(s.handleQuietPut, true))
	mux.HandleFunc("GET /api/settings/short-route", s.authed(s.handleShortGet, false))
	mux.HandleFunc("PUT /api/settings/short-route", s.authed(s.handleShortPut, true))
	mux.HandleFunc("POST /api/settings/short-route/check", s.authed(s.handleShortCheck, true))
	mux.HandleFunc("GET /api/settings/backup-copy", s.authed(s.handleCopyGet, false))
	mux.HandleFunc("PUT /api/settings/backup-copy", s.authed(s.handleCopyPut, true))
	mux.HandleFunc("POST /api/settings/backup-copy/now", s.authed(s.handleCopyNow, true))
	mux.HandleFunc("POST /api/devices/{id}/maintenance", s.authed(s.handleMaintenance, true))
	mux.HandleFunc("GET /api/chat", s.authed(s.handleChatInbox, false))
	mux.HandleFunc("GET /api/chat/key", s.authed(s.handleChatKeyGet, false))
	mux.HandleFunc("PUT /api/chat/key", s.authed(s.handleChatKeySet, true))
	mux.HandleFunc("GET /api/devices/{id}/chat", s.authed(s.handleChatGet, false))
	mux.HandleFunc("POST /api/devices/{id}/chat", s.authed(s.handleChatSend, true))
	mux.HandleFunc("POST /api/devices/{id}/chat/typing", s.authed(s.handleChatTyping, true))
	mux.HandleFunc("POST /api/devices/{id}/chat/file", s.authed(s.handleChatFileSend, true))
	mux.HandleFunc("GET /api/devices/{id}/chat/file/{file}", s.authed(s.handleChatFileGet, false))
	mux.HandleFunc("POST /api/agent/chat/file", s.handleAgentChatUpload)
	mux.HandleFunc("GET /api/agent/chat/file/{file}", s.handleAgentChatFile)
	mux.HandleFunc("POST /api/settings/email-test", s.authed(s.handleEmailTest, true))
	mux.HandleFunc("GET /api/scripts", s.authed(s.handleScripts, false))
	mux.HandleFunc("POST /api/scripts", s.authed(s.handleScriptSave, true))
	mux.HandleFunc("PUT /api/scripts/{id}", s.authed(s.handleScriptSave, true))
	mux.HandleFunc("DELETE /api/scripts/{id}", s.authed(s.handleScriptDelete, true))
	mux.HandleFunc("POST /api/run/script", s.authed(s.handleRunScript, true))
	mux.HandleFunc("POST /api/run/scan", s.authed(s.handleRunScan, true))
	mux.HandleFunc("GET /api/runs", s.authed(s.handleRuns, false))
	mux.HandleFunc("GET /api/runs/{id}", s.authed(s.handleRun, false))
	mux.HandleFunc("GET /api/schedules", s.authed(s.handleSchedules, false))
	mux.HandleFunc("POST /api/schedules", s.authed(s.handleScheduleSave, true))
	mux.HandleFunc("PUT /api/schedules/{id}", s.authed(s.handleScheduleSave, true))
	mux.HandleFunc("DELETE /api/schedules/{id}", s.authed(s.handleScheduleDelete, true))
	mux.HandleFunc("POST /api/schedules/{id}/run", s.authed(s.handleScheduleRunNow, true))
	mux.HandleFunc("GET /api/apps/catalogue", s.authed(s.handleAppCatalogue, false))
	mux.HandleFunc("GET /api/apps/logo/{host}", s.authed(s.handleAppLogo, false))
	mux.HandleFunc("GET /api/apps/search", s.authed(s.handleAppSearch, false))
	mux.HandleFunc("POST /api/apps/push", s.authed(s.handleAppPush, true))
	mux.HandleFunc("POST /api/software/remove", s.authed(s.handleSoftwareRemove, true))
	mux.HandleFunc("GET /api/apps/jobs", s.authed(s.handleAppJobs, false))
	mux.HandleFunc("DELETE /api/apps/jobs/{id}", s.authed(s.handleAppJobCancel, true))
	mux.HandleFunc("GET /api/packages", s.authed(s.handlePackages, false))
	mux.HandleFunc("POST /api/packages", s.authed(s.handlePackageAdd, true))
	mux.HandleFunc("POST /api/packages/upload", s.authed(s.handlePackageUpload, true))
	mux.HandleFunc("DELETE /api/packages/{id}", s.authed(s.handlePackageDelete, true))
	mux.HandleFunc("POST /api/deploy", s.authed(s.handleDeploy, true))
	mux.HandleFunc("GET /ws/ui", s.handleUIChannel)
	mux.HandleFunc("POST /api/viewer-ticket", s.authed(s.handleViewerTicket, true))
	mux.HandleFunc("GET /api/viewer-ticket/{ticket}", s.authed(s.handleViewerState, false))
	mux.HandleFunc("POST /api/devices/{id}/connect-now", s.authed(s.handleConnectNow, true))
	mux.HandleFunc("GET /ws/viewer", s.handleViewerWS)

	_ = mime.AddExtensionType(".webmanifest", "application/manifest+json")
	sub, _ := fs.Sub(webFS, "web")
	mux.Handle("GET /", http.FileServerFS(sub))

	return s.secure(mux)
}

// secure adds security headers to every response.
func (s *Server) secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=(), usb=(), interest-cohort=()")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("X-Permitted-Cross-Domain-Policies", "none")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' blob: data:; style-src 'self' 'unsafe-inline'; "+
			"connect-src 'self' ws: wss:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		if !s.cfg.Dev {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

// ---- helpers ----

func (s *Server) clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if s.cfg.TrustProxy {
		if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
			if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
				parts := strings.Split(xff, ",")
				if last := strings.TrimSpace(parts[len(parts)-1]); net.ParseIP(last) != nil {
					return last
				}
			}
		}
	}
	return host
}

func (s *Server) cookieName() string {
	if s.cfg.Dev {
		return "helm_session"
	}
	return "__Host-helm"
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	// a client that trickles its body must not hold the connection open
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Now().Add(30 * time.Second))
	defer func() { _ = rc.SetReadDeadline(time.Time{}) }()
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(v); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid request body")
		return false
	}
	return true
}

// sameOrigin reports whether the Origin header (if any) matches the Host.
func sameOrigin(r *http.Request) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		// no Origin (older clients, some tools): fall back to Referer when the browser sent one
		if ref := r.Header.Get("Referer"); ref != "" {
			u, err := url.Parse(ref)
			return err == nil && strings.EqualFold(u.Host, r.Host)
		}
		return true
	}
	u, err := url.Parse(o)
	if err != nil {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}

type authedFunc func(w http.ResponseWriter, r *http.Request, sess *session)

// authed wraps a handler with session authentication. When mutating is true the
// request must carry the CSRF token and a same-origin Origin header.
func (s *Server) authed(fn authedFunc, mutating bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sess := s.sessionFor(r)
		if sess == nil {
			writeErr(w, http.StatusUnauthorized, "not signed in")
			return
		}
		if sess.Role == "viewer" && (viewerBlocked(r.URL.Path) || mutating && !viewerMay(r.URL.Path)) {
			writeErr(w, http.StatusForbidden, "your account is read-only")
			return
		}
		if mutating {
			if !sameOrigin(r) || !ctEq(r.Header.Get("X-CSRF-Token"), sess.CSRF) {
				writeErr(w, http.StatusForbidden, "bad CSRF token")
				return
			}
		}
		fn(w, withActor(r, sess.User), sess)
	}
}

// viewerBlocked lists reads that hand out secrets or installers.
func viewerBlocked(path string) bool {
	for _, p := range []string{"/api/backups/", "/api/tokens", "/api/settings", "/api/agent/package/", "/api/users"} {
		if strings.HasPrefix(path, p) {
			return true
		}
	}
	return strings.HasSuffix(path, "/download")
}

// viewerMay lists the few changes a read-only user can still make: sign out and manage their own sign-in.
func viewerMay(path string) bool {
	return path == "/api/logout" || path == "/api/stepup" || path == "/api/prefs" || strings.HasPrefix(path, "/api/account/")
}

func (s *Server) sessionFor(r *http.Request) *session {
	c, err := r.Cookie(s.cookieName())
	if err != nil {
		return nil
	}
	return s.sess.get(c.Value)
}

// needStepUp writes a 428 and returns false when a recent 2FA check is missing.
func (s *Server) needStepUp(w http.ResponseWriter, sess *session) bool {
	if s.sess.stepUpValid(sess) {
		return true
	}
	writeErr(w, http.StatusPreconditionRequired, "stepup_required")
	return false
}

// officialRepo publishes every Helm release.
const officialRepo = "aarondebbs/helm-app"
